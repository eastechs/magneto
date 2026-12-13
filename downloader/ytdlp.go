package downloader

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"app/outbound"
	"app/vault"
)

type YtdlpInfo struct {
	Available bool   `json:"available"`
	Binary    string `json:"binary"`
	Version   string `json:"version"`
}

func ProbeYtdlp(bin string) YtdlpInfo {
	bin = strings.TrimSpace(bin)
	if bin == "" {
		bin = "yt-dlp"
	}

	resolved, err := exec.LookPath(bin)
	if err != nil {
		return YtdlpInfo{Available: false, Binary: bin}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	out, err := exec.CommandContext(ctx, resolved, "--version").Output()
	if err != nil {
		return YtdlpInfo{Available: true, Binary: resolved}
	}

	return YtdlpInfo{
		Available: true,
		Binary:    resolved,
		Version:   strings.TrimSpace(string(out)),
	}
}

func IsMediaPageURL(rawURL string) bool {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return false
	}

	// Never hijack direct file/archive/torrent downloads...
	ext := strings.ToLower(path.Ext(parsed.Path))
	switch ext {
	case ".torrent", ".zip", ".rar", ".7z", ".tar", ".gz", ".tgz", ".bz2", ".xz", ".zst",
		".iso", ".dmg", ".pkg", ".deb", ".rpm", ".exe", ".pdf", ".mp4", ".mkv", ".mp3", ".flac", ".wav":
		return false
	}

	host := strings.ToLower(parsed.Hostname())
	host = strings.TrimPrefix(host, "www.")
	host = strings.TrimPrefix(host, "m.")

	for _, mediaHost := range []string{
		"youtube.com", "youtu.be", "music.youtube.com",
		"vimeo.com", "twitch.tv", "clips.twitch.tv",
		"tiktok.com", "instagram.com", "soundcloud.com",
		"dailymotion.com", "rumble.com", "bilibili.com",
		"loom.com", "bandcamp.com",
	} {
		if host == mediaHost || strings.HasSuffix(host, "."+mediaHost) {
			return true
		}
	}

	return false
}

func (e *MagnetoEngine) downloadMedia(ctx context.Context, req Request, onProgress func(Progress)) (Result, error) {
	parsed, err := url.Parse(strings.TrimSpace(req.Source))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return Result{}, errors.New("downloader: media URL must use http or https")
	}

	host := strings.ToLower(strings.TrimSuffix(parsed.Hostname(), "."))
	if host == "" || parsed.User != nil || host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return Result{}, outbound.ErrPrivate
	}
	// Re-check all initial answers. Native follow-up requests also need OS egress controls.
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil || len(ips) == 0 {
		return Result{}, errors.New("media host lookup failed")
	}
	for _, addr := range ips {
		if !outbound.Public(addr) {
			return Result{}, outbound.ErrPrivate
		}
	}
	bin := strings.TrimSpace(e.ytdlpBin)
	if bin == "" {
		bin = "yt-dlp"
	}
	resolvedBin, err := exec.LookPath(bin)
	if err != nil {
		return Result{}, fmt.Errorf("yt-dlp not found (%q); install yt-dlp and ffmpeg or set MAGNETO_YTDLP_BIN", bin)
	}

	destDirRel := vault.NormalizeRel(req.TargetDir)
	absDestDir, err := e.vault.EnsureDir(destDirRel)
	if err != nil {
		return Result{}, err
	}

	stageDir := filepath.Join(req.stage, "media")
	if err := os.MkdirAll(stageDir, 0700); err != nil {
		return Result{}, err
	}
	args := []string{
		"--ignore-config", "--no-plugin-dirs", "--no-overwrites", "--newline",
		"--no-playlist", "--continue",
		"--restrict-filenames",
		"--no-color",
		"--paths", "temp:" + stageDir,
		"--paths", "home:" + stageDir,
		"--output", "%(title).140s [%(id)s].%(ext)s",
		"--progress-template", "download:MAGNETO_PROG|%(progress.downloaded_bytes)s|%(progress.total_bytes)s|%(progress.total_bytes_estimate)s|%(progress.speed)s",
		"--print", "after_move:MAGNETO_FILE|%(filepath)s",
	}

	switch strings.ToLower(strings.TrimSpace(req.MediaFormat)) {
	case "audio":
		args = append(args, "-x", "--audio-format", "mp3", "--audio-quality", "0")
	case "1080p":
		args = append(args, "-f", "bestvideo[height<=1080]+bestaudio/best[height<=1080]/best", "--merge-output-format", "mp4")
	case "720p":
		args = append(args, "-f", "bestvideo[height<=720]+bestaudio/best[height<=720]/best", "--merge-output-format", "mp4")
	default:
		args = append(args, "-f", "bestvideo+bestaudio/best", "--merge-output-format", "mp4")
	}

	if e.downloadLimitKBps > 0 {
		args = append(args, "--limit-rate", fmt.Sprintf("%d", e.mediaRate()))
	}

	args = append(args, "--", req.Source)

	cmd := exec.CommandContext(ctx, resolvedBin, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + stageDir, "TMPDIR=" + stageDir, "LANG=C.UTF-8"}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return Result{}, fmt.Errorf("yt-dlp stdout pipe: %w", err)
	}
	cmd.Stderr = cmd.Stdout

	if err := cmd.Start(); err != nil {
		return Result{}, fmt.Errorf("start yt-dlp: %w", err)
	}

	var (
		finalFile string

		lastEmit time.Time
	)

	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 0, 64*1024), 512*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}

		if strings.HasPrefix(line, "MAGNETO_FILE|") {
			finalFile = strings.TrimPrefix(line, "MAGNETO_FILE|")
			continue
		}

		if strings.HasPrefix(line, "MAGNETO_PROG|") {
			if onProgress != nil && time.Since(lastEmit) >= 800*time.Millisecond {
				if p, ok := parseYtdlpProgress(line); ok {
					lastEmit = time.Now()
					onProgress(p)
				}
			}
			continue
		}

	}

	waitErr := cmd.Wait()
	if ctx.Err() != nil {
		return Result{}, ctx.Err()
	}
	if waitErr != nil {

		return Result{}, fmt.Errorf("yt-dlp failed: %w", waitErr)
	}

	if finalFile == "" {
		return Result{}, errors.New("yt-dlp finished without reporting an output file path")
	}

	if filepath.Dir(filepath.Clean(finalFile)) != stageDir {
		return Result{}, vault.ErrInvalidPath
	}
	info, err := os.Lstat(finalFile)
	if err != nil {
		return Result{}, fmt.Errorf("stat yt-dlp output: %w", err)
	}

	if !info.Mode().IsRegular() {
		return Result{}, vault.ErrInvalidPath
	}
	finalFile, err = vault.MoveUnique(finalFile, absDestDir, vault.SanitizeName(info.Name()))
	if err != nil {
		return Result{}, err
	}
	destRel, err := e.vault.Relative(finalFile)
	if err != nil || destRel == "" {
		return Result{}, fmt.Errorf("resolve yt-dlp output path: %w", err)
	}

	return Result{
		Name:           filepath.Base(finalFile),
		DestinationRel: destRel,
		TotalBytes:     info.Size(),
	}, nil
}

func parseYtdlpProgress(line string) (Progress, bool) {
	parts := strings.Split(line, "|")
	if len(parts) < 5 {
		return Progress{}, false
	}

	downloaded := parseFloatInt64(parts[1])
	total := parseFloatInt64(parts[2])
	if total <= 0 {
		total = parseFloatInt64(parts[3])
	}
	speed := parseFloatInt64(parts[4])

	return Progress{
		Phase:           "downloading",
		DownloadedBytes: downloaded,
		TotalBytes:      max(total, downloaded),
		DownloadSpeed:   speed,
	}, true
}

func parseFloatInt64(raw string) int64 {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "NA" || raw == "None" {
		return 0
	}
	f, err := strconv.ParseFloat(raw, 64)
	if err != nil || f < 0 {
		return 0
	}
	return int64(f)
}
