package downloader

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/http/cookiejar"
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
	torrentRunner     func(ctx context.Context, req Request, onProgress func(Progress)) (Result, error)

	mu     sync.Mutex
	client *torrent.Client
}

const maxTorrentFileBytes = 16 << 20

func New(cfg Config) *MagnetoEngine {
	return &MagnetoEngine{
		vault:             cfg.Vault,
		torrentPort:       cfg.TorrentPort,
		allowSeeding:      cfg.AllowSeeding,
		downloadLimitKBps: cfg.DownloadLimitKBps,
		ytdlpBin:          cfg.YtdlpBin,
		httpClient: &http.Client{
			Timeout: 0, // Stream large files without a short total timeout...
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if strings.EqualFold(req.URL.Scheme, "magnet") {
					return http.ErrUseLastResponse
				}
				if len(via) >= 10 {
					return errors.New("stopped after 10 redirects")
				}
				return nil
			},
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

	downloadsDir, err := e.vault.InternalDir(".magneto-downloads")
	if err != nil {
		return nil, err
	}

	cfg := torrent.NewDefaultClientConfig()
	cfg.DataDir = downloadsDir
	cfg.DefaultStorage = storage.NewFileOpts(storage.NewFileClientOpts{
		ClientBaseDir:   downloadsDir,
		PieceCompletion: storage.NewMapPieceCompletion(),
		KeepFileModes:   true,
		DisableMmap:     true,
	})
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

	workDir := absDestDir
	var stageDir string
	if !e.allowSeeding {
		downloadsDir, dirErr := e.vault.InternalDir(".magneto-downloads")
		if dirErr != nil {
			return Result{}, dirErr
		}
		stageDir, err = os.MkdirTemp(downloadsDir, fmt.Sprintf("transfer-%d-", req.TransferID))
		if err != nil {
			return Result{}, fmt.Errorf("create torrent staging dir: %w", err)
		}
		defer os.RemoveAll(stageDir)
		workDir = stageDir
	}

	torStorage := storage.NewFileOpts(storage.NewFileClientOpts{
		ClientBaseDir:   workDir,
		PieceCompletion: storage.NewMapPieceCompletion(),
		KeepFileModes:   true,
		DisableMmap:     true,
	})
	storageClosed := false
	closeStorage := func() {
		if !storageClosed {
			storageClosed = true
			_ = torStorage.Close()
		}
	}
	if !e.allowSeeding {
		defer closeStorage()
	}
	spec.Storage = torStorage

	t, isNew, err := client.AddTorrentSpec(spec)
	if err != nil {
		return Result{}, fmt.Errorf("add torrent: %w", err)
	}
	dropped := false
	dropTorrent := func() {
		if isNew && !dropped {
			dropped = true
			t.Drop()
		}
	}
	if isNew && !e.allowSeeding {
		defer dropTorrent()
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
			dropTorrent()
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
			dropTorrent()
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

	var firstFileRel string
	if files := t.Files(); len(files) > 0 {
		firstFileRel = filepath.FromSlash(files[0].Path())
	}

	// Release open torrent handles before moving completed files out of staging...
	if !e.allowSeeding {
		dropTorrent()
		closeStorage()
	}

	absOutput := filepath.Join(workDir, filepath.FromSlash(rawName))
	if _, statErr := os.Stat(absOutput); statErr != nil && firstFileRel != "" {
		firstPath := filepath.Join(workDir, firstFileRel)
		if _, err := os.Stat(firstPath); err == nil {
			absOutput = firstPath
		}
	}

	if stageDir != "" {
		if len(selectedSet) > 0 {
			removePartFiles(stageDir)
		}
		movedPath, moveErr := moveStagedOutput(absOutput, absDestDir)
		if moveErr != nil {
			return Result{}, fmt.Errorf("finalize torrent output: %w", moveErr)
		}
		absOutput = movedPath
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

func moveStagedOutput(srcPath, absDestDir string) (string, error) {
	if _, err := os.Stat(srcPath); err != nil {
		return "", err
	}
	dstPath := uniqueFilePath(absDestDir, filepath.Base(srcPath))
	if err := os.Rename(srcPath, dstPath); err != nil {
		return "", err
	}
	return dstPath, nil
}

func removePartFiles(root string) {
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if strings.HasSuffix(strings.ToLower(d.Name()), ".part") {
			_ = os.Remove(p)
		}
		return nil
	})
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

func (e *MagnetoEngine) runTorrent(ctx context.Context, req Request, onProgress func(Progress)) (Result, error) {
	if e.torrentRunner != nil {
		return e.torrentRunner(ctx, req, onProgress)
	}
	return e.downloadTorrent(ctx, req, onProgress)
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
	httpReq.Header.Set("Accept", "application/x-bittorrent, */*;q=0.8")

	client := *e.httpClient
	if jar, jarErr := cookiejar.New(nil); jarErr == nil {
		client.Jar = jar
	}

	resp, err := client.Do(httpReq)
	if err != nil {
		return Result{}, fmt.Errorf("download url: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		loc := strings.TrimSpace(resp.Header.Get("Location"))
		if strings.HasPrefix(strings.ToLower(loc), "magnet:?") {
			_ = resp.Body.Close()
			return e.runTorrent(ctx, Request{
				TransferID:    req.TransferID,
				SourceType:    SourceMagnet,
				Source:        loc,
				TargetDir:     req.TargetDir,
				SelectedFiles: req.SelectedFiles,
			}, onProgress)
		}
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return Result{}, fmt.Errorf("download failed with HTTP %d", resp.StatusCode)
	}

	finalURL := parsed
	if resp.Request != nil && resp.Request.URL != nil {
		finalURL = resp.Request.URL
	}

	filename := filenameFromResponse(resp, finalURL)
	expectedTorrent := looksLikeTorrentResponse(resp, filename)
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
		if expectedTorrent {
			onProgress(Progress{
				Name:  strings.TrimSuffix(filepath.Base(absTarget), filepath.Ext(absTarget)),
				Phase: "fetching_metadata",
			})
		} else {
			onProgress(Progress{
				Name:       filepath.Base(absTarget),
				Phase:      "downloading",
				TotalBytes: max(totalBytes, 0),
			})
		}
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

			if !expectedTorrent {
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

	if expectedTorrent && downloaded == 0 {
		return Result{}, errors.New("URL returned an empty .torrent file")
	}

	if downloaded > 0 && downloaded <= maxTorrentFileBytes && (expectedTorrent || fileStartsWithBencodeDict(tmpPath)) {
		if isValidTorrentFile(tmpPath) {
			torrentPath, moveErr := e.stageDownloadedTorrent(tmpPath)
			if moveErr != nil {
				return Result{}, moveErr
			}
			cleanup = false
			defer os.Remove(torrentPath)

			return e.runTorrent(ctx, Request{
				TransferID:    req.TransferID,
				SourceType:    SourceTorrent,
				Source:        torrentPath,
				TargetDir:     req.TargetDir,
				SelectedFiles: req.SelectedFiles,
			}, onProgress)
		}

		if expectedTorrent {
			ct := strings.ToLower(resp.Header.Get("Content-Type"))
			if strings.Contains(ct, "text/html") {
				return Result{}, errors.New("URL returned an HTML page instead of a .torrent file (authentication or cookies may be required)")
			}
			return Result{}, errors.New("URL did not return a valid .torrent file")
		}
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

func looksLikeTorrentResponse(resp *http.Response, filename string) bool {
	if strings.EqualFold(filepath.Ext(filename), ".torrent") {
		return true
	}
	if ct := resp.Header.Get("Content-Type"); ct != "" {
		if mediaType, _, err := mime.ParseMediaType(ct); err == nil {
			lower := strings.ToLower(mediaType)
			if lower == "application/x-bittorrent" || strings.Contains(lower, "bittorrent") {
				return true
			}
		}
	}
	return false
}

func fileStartsWithBencodeDict(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()

	var b [1]byte
	n, err := f.Read(b[:])
	return err == nil && n == 1 && b[0] == 'd'
}

func isValidTorrentFile(path string) bool {
	mi, err := metainfo.LoadFromFile(path)
	if err != nil || len(mi.InfoBytes) == 0 {
		return false
	}
	info, err := mi.UnmarshalInfo()
	return err == nil && info.TotalLength() >= 0 && info.PieceLength > 0
}

func (e *MagnetoEngine) stageDownloadedTorrent(tmpPath string) (string, error) {
	dir, err := e.vault.InternalDir(".magneto-torrents")
	if err != nil {
		return "", fmt.Errorf("create torrent staging dir: %w", err)
	}
	dst, err := os.CreateTemp(dir, "remote-*.torrent")
	if err != nil {
		return "", fmt.Errorf("stage torrent file: %w", err)
	}
	dstPath := dst.Name()
	_ = dst.Close()

	if err := os.Rename(tmpPath, dstPath); err != nil {
		_ = os.Remove(dstPath)
		return "", fmt.Errorf("move staged torrent file: %w", err)
	}

	return dstPath, nil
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
