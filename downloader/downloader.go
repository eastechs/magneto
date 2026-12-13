package downloader

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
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

	"app/outbound"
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
	stage         string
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
	IdleTimeout       time.Duration
	MaxTorrentBytes   int64
	Concurrency       int
	Vault             *vault.Vault
	TorrentPort       int
	AllowSeeding      bool
	DownloadLimitKBps int
	YtdlpBin          string
}

type MagnetoEngine struct {
	idle              time.Duration
	limiter           *rate.Limiter
	mediaSlots        chan struct{}
	mediaMu           sync.Mutex
	mediaCount        int
	maxTorrentBytes   int64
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

const maxTorrentFileBytes = 32 << 20

func New(cfg Config) *MagnetoEngine {
	var limiter *rate.Limiter
	if cfg.DownloadLimitKBps > 0 {
		bps := cfg.DownloadLimitKBps * 1024
		limiter = rate.NewLimiter(rate.Limit(bps), max(bps, 256*1024))
	}
	if cfg.MaxTorrentBytes <= 0 {
		cfg.MaxTorrentBytes = maxTorrentFileBytes
	}
	return &MagnetoEngine{
		mediaSlots:        make(chan struct{}, max(1, cfg.Concurrency)),
		idle:              cfg.IdleTimeout,
		limiter:           limiter,
		maxTorrentBytes:   cfg.MaxTorrentBytes,
		vault:             cfg.Vault,
		torrentPort:       cfg.TorrentPort,
		allowSeeding:      cfg.AllowSeeding,
		downloadLimitKBps: cfg.DownloadLimitKBps,
		ytdlpBin:          cfg.YtdlpBin,
		httpClient:        outbound.Client(0),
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

func (e *MagnetoEngine) download(ctx context.Context, req Request, onProgress func(Progress)) (Result, error) {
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
	cfg.HTTPDialContext = outbound.Dial
	cfg.TrackerDialContext = outbound.Dial
	cfg.LookupTrackerIp = trackerIPs
	cfg.IPBlocklist = privateNetworks{}
	cfg.DisableWebtorrent = true
	cfg.NoDefaultPortForwarding = true
	cfg.ListenPort = e.torrentPort
	cfg.Seed = e.allowSeeding
	cfg.NoUpload = !e.allowSeeding
	cfg.NoDHT = false
	cfg.DisablePEX = false
	cfg.AcceptPeerConnections = true
	if e.limiter != nil {
		cfg.DownloadRateLimiter = e.limiter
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
		stageDir = filepath.Join(req.stage, "torrent")
		if err = os.MkdirAll(stageDir, 0700); err != nil {
			return Result{}, err
		}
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
	if !isNew {
		closeStorage()
		return Result{}, errors.New("torrent already active")
	}
	if !e.allowSeeding {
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
				targetFiles = append(targetFiles, f)
				targetTotal += f.Length()
			} else {
				f.SetPriority(torrent.PiecePriorityNone)
			}
		}
	}

	if len(selectedSet) > 0 && len(targetFiles) == 0 {
		dropTorrent()
		return Result{}, errors.New("none of the selected files exist in this torrent")
	}
	if len(selectedSet) == 0 {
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

	missing := missingBytes()
	if missing < 0 || missing > math.MaxInt64-e.vault.MinFreeBytes {
		dropTorrent()
		return Result{}, vault.ErrLowDiskSpace
	}
	if err := e.vault.CheckFreeSpace(e.vault.MinFreeBytes + missing); err != nil {
		dropTorrent()
		return Result{}, err
	}
	if len(targetFiles) == 0 {
		t.DownloadAll()
	} else {
		for _, f := range targetFiles {
			f.Download()
		}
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
			if err := e.vault.CheckFreeSpace(e.vault.MinFreeBytes); err != nil {
				dropTorrent()
				return Result{}, err
			}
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
	return vault.MoveUnique(srcPath, absDestDir, vault.SanitizeName(filepath.Base(srcPath)))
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

	resp, offset, err := openResponse(&client, httpReq, req.stage, req.TransferID)
	if err != nil {
		return Result{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		loc := strings.TrimSpace(resp.Header.Get("Location"))
		if strings.HasPrefix(strings.ToLower(loc), "magnet:?") {
			_ = resp.Body.Close()
			return e.runTorrent(ctx, Request{stage: req.stage,
				TransferID:    req.TransferID,
				SourceType:    SourceMagnet,
				Source:        loc,
				TargetDir:     req.TargetDir,
				SelectedFiles: req.SelectedFiles,
			}, onProgress)
		}
	}

	if resp.StatusCode != 200 && !(resp.StatusCode == 206 && offset > 0) {
		return Result{}, fmt.Errorf("download failed with HTTP %d", resp.StatusCode)
	}

	finalURL := parsed
	if resp.Request != nil && resp.Request.URL != nil {
		finalURL = resp.Request.URL
	}

	if resp.ContentLength > 0 {
		if resp.ContentLength > math.MaxInt64-e.vault.MinFreeBytes {
			return Result{}, vault.ErrLowDiskSpace
		}
		if err := e.vault.CheckFreeSpace(e.vault.MinFreeBytes + resp.ContentLength); err != nil {
			return Result{}, err
		}
	}
	filename := filenameFromResponse(resp, finalURL)
	expectedTorrent := looksLikeTorrentResponse(resp, filename)
	destDirRel := vault.NormalizeRel(req.TargetDir)
	absDestDir, err := e.vault.EnsureDir(destDirRel)
	if err != nil {
		return Result{}, err
	}

	tmpPath := filepath.Join(req.stage, "http.part")
	out, err := os.OpenFile(tmpPath, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0600)
	if err != nil {
		return Result{}, err
	}
	defer out.Close()
	writer := e.vault.Writer(out)
	totalBytes := resp.ContentLength + offset
	if expectedTorrent && totalBytes > e.maxTorrentBytes {
		return Result{}, fmt.Errorf("torrent metadata exceeds %d bytes", e.maxTorrentBytes)
	}
	downloaded, lastBytes := offset, offset
	lastTick := time.Now()
	buf := make([]byte, 64*1024)

	limiter := e.limiter
	if onProgress != nil {
		if expectedTorrent {
			onProgress(Progress{
				Name:  strings.TrimSuffix(filename, filepath.Ext(filename)),
				Phase: "fetching_metadata",
			})
		} else {
			onProgress(Progress{
				Name: filename, DownloadedBytes: offset,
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
			if _, writeErr := writer.Write(buf[:n]); writeErr != nil {
				return Result{}, fmt.Errorf("write file: %w", writeErr)
			}
			downloaded += int64(n)
			if expectedTorrent && downloaded > e.maxTorrentBytes {
				return Result{}, fmt.Errorf("torrent metadata exceeds %d bytes", e.maxTorrentBytes)
			}

			if !expectedTorrent {
				if now := time.Now(); now.Sub(lastTick) >= time.Second && onProgress != nil {
					elapsed := now.Sub(lastTick).Seconds()
					speed := int64(float64(downloaded-lastBytes) / elapsed)
					lastBytes = downloaded
					lastTick = now
					onProgress(Progress{
						Name:            filename,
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

	if totalBytes > 0 && downloaded != totalBytes {
		return Result{}, io.ErrUnexpectedEOF
	}
	if err := out.Sync(); err != nil {
		return Result{}, err
	}
	if err := out.Close(); err != nil {
		return Result{}, err
	}

	if expectedTorrent && downloaded == 0 {
		return Result{}, errors.New("URL returned an empty .torrent file")
	}

	if downloaded > 0 && downloaded <= e.maxTorrentBytes && (expectedTorrent || fileStartsWithBencodeDict(tmpPath)) {
		if isValidTorrentFile(tmpPath) {
			torrentPath, moveErr := e.stageDownloadedTorrent(tmpPath)
			if moveErr != nil {
				return Result{}, moveErr
			}

			defer os.Remove(torrentPath)

			return e.runTorrent(ctx, Request{stage: req.stage,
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

	absTarget, err := vault.MoveUnique(tmpPath, absDestDir, filename)
	if err != nil {
		return Result{}, fmt.Errorf("finalize download: %w", err)
	}

	filename = filepath.Base(absTarget)

	finalTotal := downloaded
	if onProgress != nil {
		onProgress(Progress{
			Name:            filename,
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
		Name:           filename,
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
