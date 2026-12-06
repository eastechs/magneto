package downloader

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/anacrolix/torrent"
	"github.com/anacrolix/torrent/metainfo"
	"github.com/anacrolix/torrent/storage"
	"golang.org/x/time/rate"

	"app/vault"
)

type SourceType string

const (
	SourceMagnet  SourceType = "magnet"
	SourceTorrent SourceType = "torrent"
	SourceURL     SourceType = "url"
	SourceMedia   SourceType = "media"
)

type Request struct {
	TransferID    int64
	SourceType    SourceType
	Source        string
	TargetDir     string
	MediaFormat   string
	SelectedFiles []string
}

type TorrentFile struct {
	Path     string `json:"path"`
	Length   int64  `json:"length"`
	Selected bool   `json:"selected"`
}

type Progress struct {
	Name            string
	InfoHash        string
	Phase           string
	DownloadedBytes int64
	TotalBytes      int64
	DownloadSpeed   int64
	Peers           int
}

type Result struct {
	Name           string
	InfoHash       string
	DestinationRel string
	TotalBytes     int64
	Files          []TorrentFile
}

type Engine interface {
	Download(ctx context.Context, req Request, onProgress func(Progress)) (Result, error)
}

type Config struct {
	Vault             *vault.Vault
	TorrentPort       int
	AllowSeeding      bool
	DownloadLimitKBps int
	YtdlpBin          string
}

type MagnetoEngine struct {
	vault             *vault.Vault
	torrentPort       int
	allowSeeding      bool
	downloadLimitKBps int
	ytdlpBin          string
	httpClient        *http.Client

	mu     sync.Mutex
	client *torrent.Client
}

func New(cfg Config) *MagnetoEngine {
	return &MagnetoEngine{
		vault:             cfg.Vault,
		torrentPort:       cfg.TorrentPort,
		allowSeeding:      cfg.AllowSeeding,
		downloadLimitKBps: cfg.DownloadLimitKBps,
		ytdlpBin:          cfg.YtdlpBin,
		httpClient: &http.Client{
			Timeout: 0, // Stream large files without a short total timeout...
			Transport: &http.Transport{
				ResponseHeaderTimeout: 30 * time.Second,
				IdleConnTimeout:       90 * time.Second,
			},
		},
	}
}

func (e *MagnetoEngine) Close() {
	e.mu.Lock()
	defer e.mu.Unlock()

	if e.client != nil {
		e.client.Close()
		e.client = nil
	}
}

func (e *MagnetoEngine) Download(ctx context.Context, req Request, onProgress func(Progress)) (Result, error) {
	switch req.SourceType {
	case SourceMagnet, SourceTorrent:
		return e.downloadTorrent(ctx, req, onProgress)
	case SourceURL:
		return e.downloadHTTP(ctx, req, onProgress)
	case SourceMedia:
		return e.downloadMedia(ctx, req, onProgress)
	default:
		return Result{}, fmt.Errorf("downloader: unsupported source type %q", req.SourceType)
	}
}

func (e *MagnetoEngine) torrentClient() (*torrent.Client, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	if e.client != nil {
		return e.client, nil
	}

	absRoot, err := e.vault.EnsureRoot()
	if err != nil {
		return nil, err
	}

	cfg := torrent.NewDefaultClientConfig()
	cfg.DataDir = absRoot
	cfg.ListenPort = e.torrentPort
	cfg.Seed = e.allowSeeding
	cfg.NoUpload = !e.allowSeeding
	cfg.NoDHT = false
	cfg.DisablePEX = false
	cfg.AcceptPeerConnections = true
	if e.downloadLimitKBps > 0 {
		bytesPerSec := e.downloadLimitKBps * 1024
		cfg.DownloadRateLimiter = rate.NewLimiter(rate.Limit(bytesPerSec), max(bytesPerSec, 256*1024))
	}

	client, err := torrent.NewClient(cfg)
	if err != nil {
		// Fall back to an ephemeral port if the configured port is already bound...
		cfg.ListenPort = 0
		client, err = torrent.NewClient(cfg)
		if err != nil {
			return nil, fmt.Errorf("start torrent client: %w", err)
		}
	}

	e.client = client

	return client, nil
}

func (e *MagnetoEngine) downloadTorrent(ctx context.Context, req Request, onProgress func(Progress)) (Result, error) {
	client, err := e.torrentClient()
	if err != nil {
		return Result{}, err
	}

	destDirRel := vault.NormalizeRel(req.TargetDir)
	absDestDir, err := e.vault.EnsureDir(destDirRel)
	if err != nil {
		return Result{}, err
	}

	spec, err := torrentSpec(req)
	if err != nil {
		return Result{}, err
	}
	spec.Storage = storage.NewFile(absDestDir)

	t, isNew, err := client.AddTorrentSpec(spec)
	if err != nil {
		return Result{}, fmt.Errorf("add torrent: %w", err)
	}
	if isNew && !e.allowSeeding {
		defer t.Drop()
	}

	infoHash := t.InfoHash().HexString()
	reportMetadata := func() {
		if onProgress == nil {
			return
		}
		stats := t.Stats()
		onProgress(Progress{
			Name:     t.Name(),
			InfoHash: infoHash,
			Phase:    "fetching_metadata",
			Peers:    stats.ActivePeers,
		})
	}

	reportMetadata()

	metaTicker := time.NewTicker(2 * time.Second)
	for {
		select {
		case <-t.GotInfo():
			metaTicker.Stop()
			goto gotInfo
		case <-ctx.Done():
			metaTicker.Stop()
			if isNew {
				t.Drop()
			}
			return Result{}, ctx.Err()
		case <-metaTicker.C:
			reportMetadata()
		}
	}

gotInfo:
	selectedSet := make(map[string]struct{}, len(req.SelectedFiles))
	for _, f := range req.SelectedFiles {
		selectedSet[strings.TrimSpace(f)] = struct{}{}
	}

	var torrentFiles []TorrentFile
	var targetFiles []*torrent.File
	var targetTotal int64

	if len(selectedSet) > 0 {
		for _, f := range t.Files() {
			dp := f.DisplayPath()
			_, wanted := selectedSet[dp]
			if !wanted {
				_, wanted = selectedSet[f.Path()]
			}
			torrentFiles = append(torrentFiles, TorrentFile{
				Path:     dp,
				Length:   f.Length(),
				Selected: wanted,
			})
			if wanted {
				f.Download()
				targetFiles = append(targetFiles, f)
				targetTotal += f.Length()
			} else {
				f.SetPriority(torrent.PiecePriorityNone)
			}
		}
	}

	if len(targetFiles) == 0 {
		t.DownloadAll()
		targetTotal = t.Length()
		for _, f := range t.Files() {
			torrentFiles = append(torrentFiles, TorrentFile{
				Path:     f.DisplayPath(),
				Length:   f.Length(),
				Selected: true,
			})
		}
	}

	completedBytes := func() int64 {
		if len(targetFiles) == 0 {
			return t.BytesCompleted()
		}
		var sum int64
		for _, f := range targetFiles {
			sum += f.BytesCompleted()
		}
		return sum
	}

	missingBytes := func() int64 {
		if len(targetFiles) == 0 {
			return t.BytesMissing()
		}
		return max(targetTotal-completedBytes(), 0)
	}

	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()

	var lastBytes int64
	lastTick := time.Now()

	report := func() {
		if onProgress == nil {
			return
		}
		now := time.Now()
		completed := completedBytes()
		elapsed := now.Sub(lastTick).Seconds()
		var speed int64
		if elapsed > 0 && completed >= lastBytes {
			speed = int64(float64(completed-lastBytes) / elapsed)
		}
		lastBytes = completed
		lastTick = now

		stats := t.Stats()
		onProgress(Progress{
			Name:            t.Name(),
			InfoHash:        infoHash,
			Phase:           "downloading",
			DownloadedBytes: completed,
			TotalBytes:      targetTotal,
			DownloadSpeed:   speed,
			Peers:           stats.ActivePeers,
		})
	}

	report()

	for missingBytes() > 0 {
		select {
		case <-ctx.Done():
			if isNew {
				t.Drop()
			}
			return Result{}, ctx.Err()
		case <-ticker.C:
			report()
		}
	}

	report()

	rawName := t.Name()
	if info := t.Info(); info != nil && info.BestName() != "" {
		rawName = info.BestName()
	}
	name := vault.SanitizeName(rawName)

	absOutput := filepath.Join(absDestDir, filepath.FromSlash(rawName))
	if _, statErr := os.Stat(absOutput); statErr != nil {
		if files := t.Files(); len(files) > 0 {
			firstPath := filepath.Join(absDestDir, filepath.FromSlash(files[0].Path()))
			if _, err := os.Stat(firstPath); err == nil {
				absOutput = firstPath
			}
		}
	}

	destRel, err := e.vault.Relative(absOutput)
	if err != nil || destRel == "" {
		return Result{}, fmt.Errorf("resolve torrent output path: %w", err)
	}

	return Result{
		Name:           name,
		InfoHash:       infoHash,
		DestinationRel: destRel,
		TotalBytes:     targetTotal,
		Files:          torrentFiles,
	}, nil
}

func torrentSpec(req Request) (*torrent.TorrentSpec, error) {
	if req.SourceType == SourceMagnet {
		spec, err := torrent.TorrentSpecFromMagnetUri(req.Source)
		if err != nil {
			return nil, fmt.Errorf("parse magnet link: %w", err)
		}
		return spec, nil
	}

	mi, err := metainfo.LoadFromFile(req.Source)
	if err != nil {
		return nil, fmt.Errorf("load torrent file: %w", err)
	}

	return torrent.TorrentSpecFromMetaInfo(mi), nil
}

func (e *MagnetoEngine) downloadHTTP(ctx context.Context, req Request, onProgress func(Progress)) (Result, error) {
	parsed, err := url.Parse(req.Source)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return Result{}, errors.New("downloader: URL must use http or https")
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, req.Source, nil)
	if err != nil {
		return Result{}, fmt.Errorf("build http request: %w", err)
	}
	httpReq.Header.Set("User-Agent", "Magneto/1.0")

	resp, err := e.httpClient.Do(httpReq)
	if err != nil {
		return Result{}, fmt.Errorf("download url: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return Result{}, fmt.Errorf("download failed with HTTP %d", resp.StatusCode)
	}

	filename := filenameFromResponse(resp, parsed)
	destDirRel := vault.NormalizeRel(req.TargetDir)
	absDestDir, err := e.vault.EnsureDir(destDirRel)
	if err != nil {
		return Result{}, err
	}

	absTarget := uniqueFilePath(absDestDir, filename)
	tmpPath := filepath.Join(absDestDir, ".magneto-"+filepath.Base(absTarget)+".part")

	out, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return Result{}, fmt.Errorf("create output file: %w", err)
	}

	cleanup := true
	defer func() {
		_ = out.Close()
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	totalBytes := resp.ContentLength
	var downloaded int64
	var lastBytes int64
	lastTick := time.Now()
	buf := make([]byte, 64*1024)

	var limiter *rate.Limiter
	if e.downloadLimitKBps > 0 {
		bytesPerSec := e.downloadLimitKBps * 1024
		limiter = rate.NewLimiter(rate.Limit(bytesPerSec), max(bytesPerSec, len(buf)))
	}

	if onProgress != nil {
		onProgress(Progress{
			Name:       filepath.Base(absTarget),
			Phase:      "downloading",
			TotalBytes: max(totalBytes, 0),
		})
	}

	for {
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}

		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if limiter != nil {
				if waitErr := limiter.WaitN(ctx, n); waitErr != nil {
					return Result{}, waitErr
				}
			}
			if _, writeErr := out.Write(buf[:n]); writeErr != nil {
				return Result{}, fmt.Errorf("write file: %w", writeErr)
			}
			downloaded += int64(n)

			if now := time.Now(); now.Sub(lastTick) >= time.Second && onProgress != nil {
				elapsed := now.Sub(lastTick).Seconds()
				speed := int64(float64(downloaded-lastBytes) / elapsed)
				lastBytes = downloaded
				lastTick = now
				onProgress(Progress{
					Name:            filepath.Base(absTarget),
					Phase:           "downloading",
					DownloadedBytes: downloaded,
					TotalBytes:      max(totalBytes, downloaded),
					DownloadSpeed:   speed,
				})
			}
		}

		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			return Result{}, fmt.Errorf("read response body: %w", readErr)
		}
	}

	if err := out.Close(); err != nil {
		return Result{}, err
	}
	if err := os.Rename(tmpPath, absTarget); err != nil {
		return Result{}, fmt.Errorf("finalize download: %w", err)
	}
	cleanup = false

	finalTotal := downloaded
	if onProgress != nil {
		onProgress(Progress{
			Name:            filepath.Base(absTarget),
			Phase:           "downloading",
			DownloadedBytes: downloaded,
			TotalBytes:      finalTotal,
		})
	}

	destRel, err := e.vault.Relative(absTarget)
	if err != nil {
		return Result{}, err
	}

	return Result{
		Name:           filepath.Base(absTarget),
		DestinationRel: destRel,
		TotalBytes:     finalTotal,
	}, nil
}

func filenameFromResponse(resp *http.Response, parsed *url.URL) string {
	if cd := resp.Header.Get("Content-Disposition"); cd != "" {
		if _, params, err := mime.ParseMediaType(cd); err == nil {
			if name := params["filename"]; name != "" {
				return vault.SanitizeName(filepath.Base(name))
			}
		}
	}

	base := path.Base(parsed.Path)
	if decoded, err := url.PathUnescape(base); err == nil && decoded != "" && decoded != "." && decoded != "/" {
		return vault.SanitizeName(decoded)
	}

	return "download"
}

func uniqueFilePath(dir, name string) string {
	name = vault.SanitizeName(name)
	candidate := filepath.Join(dir, name)
	if _, err := os.Stat(candidate); errors.Is(err, os.ErrNotExist) {
		return candidate
	}

	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for i := 2; i < 1000; i++ {
		next := filepath.Join(dir, fmt.Sprintf("%s (%d)%s", stem, i, ext))
		if _, err := os.Stat(next); errors.Is(err, os.ErrNotExist) {
			return next
		}
	}

	return candidate
}
