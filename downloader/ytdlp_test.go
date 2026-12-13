package downloader

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"app/vault"
)

func TestIsMediaPageURL(t *testing.T) {
	shouldMatch := []string{
		"https://www.youtube.com/watch?v=dQw4w9WgXcQ",
		"https://youtu.be/dQw4w9WgXcQ",
		"https://m.youtube.com/shorts/abc123",
		"https://music.youtube.com/watch?v=xyz",
		"https://vimeo.com/123456789",
		"https://clips.twitch.tv/FunClipName",
		"https://soundcloud.com/artist/track-name",
		"https://www.tiktok.com/@creator/video/12345",
	}
	for _, u := range shouldMatch {
		if !IsMediaPageURL(u) {
			t.Errorf("IsMediaPageURL(%q) = false, want true", u)
		}
	}

	shouldNotMatch := []string{
		"magnet:?xt=urn:btih:FDC89A91D4CE8BB1F64A4A73346A6DD0F73D8865",
		"https://example.com/archive.zip",
		"https://youtube.com/direct/video.mp4",
		"https://vimeo.com/downloads/release.torrent",
		"https://releases.ubuntu.com/24.04/ubuntu.iso",
		"ftp://youtube.com/watch?v=abc",
		"not a url",
	}
	for _, u := range shouldNotMatch {
		if IsMediaPageURL(u) {
			t.Errorf("IsMediaPageURL(%q) = true, want false", u)
		}
	}
}

func TestParseYtdlpProgress(t *testing.T) {
	p, ok := parseYtdlpProgress("MAGNETO_PROG|5242880|10485760|NA|1048576.5")
	if !ok {
		t.Fatal("expected valid progress")
	}
	if p.DownloadedBytes != 5242880 || p.TotalBytes != 10485760 || p.DownloadSpeed != 1048576 {
		t.Fatalf("unexpected progress: %+v", p)
	}

	// Falls back to estimate when exact total is NA...
	p, ok = parseYtdlpProgress("MAGNETO_PROG|2048|NA|8192|512")
	if !ok || p.TotalBytes != 8192 || p.DownloadedBytes != 2048 {
		t.Fatalf("expected estimate fallback, got %+v (ok=%v)", p, ok)
	}

	if _, ok := parseYtdlpProgress("MAGNETO_PROG|only|two"); ok {
		t.Fatal("expected malformed line to return ok=false")
	}
}

func TestDownloadMediaExecutesYtdlpAndCapturesOutput(t *testing.T) {
	tmp := t.TempDir()
	v := vault.New(filepath.Join(tmp, "vault"))

	// Create a tiny fake yt-dlp binary that verifies flags and emits progress + filepath...
	fakeBin := filepath.Join(tmp, "fake-yt-dlp")
	argsLog := filepath.Join(tmp, "args.txt")
	script := `#!/bin/sh
printf '%s\n' "$@" > ` + argsLog + `
dest=""
tempdir=""
while [ "$#" -gt 0 ]; do
  if [ "$1" = "--paths" ]; then
    case "$2" in
      home:*) dest="${2#home:}" ;;
      temp:*) tempdir="${2#temp:}" ;;
      *) dest="$2" ;;
    esac
    shift 2
    continue
  fi
  shift
done
if [ -n "$tempdir" ]; then
  printf 'partial-data' > "$tempdir/leftover.webm.part"
fi
outfile="$dest/Sample_Clip_[abc123].mp3"
printf 'fake-audio-payload' > "$outfile"
echo "MAGNETO_PROG|18|18|18|1024"
echo "MAGNETO_FILE|$outfile"
`
	if err := os.WriteFile(fakeBin, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake yt-dlp: %v", err)
	}

	engine := New(Config{
		Vault:             v,
		YtdlpBin:          fakeBin,
		DownloadLimitKBps: 500, Concurrency: 2,
	})

	var sawProgress bool
	res, err := engine.Download(context.Background(), Request{
		SourceType:  SourceMedia,
		Source:      "https://1.1.1.1/watch?v=abc123",
		TargetDir:   "YouTube",
		MediaFormat: "audio",
	}, func(p Progress) {
		if p.DownloadedBytes == 18 {
			sawProgress = true
		}
	})
	if err != nil {
		t.Fatalf("Download media failed: %v", err)
	}

	if res.Name != "Sample_Clip_[abc123].mp3" {
		t.Fatalf("unexpected Name: %q", res.Name)
	}
	if res.DestinationRel != "YouTube/Sample_Clip_[abc123].mp3" {
		t.Fatalf("unexpected DestinationRel: %q", res.DestinationRel)
	}
	if res.TotalBytes != 18 {
		t.Fatalf("unexpected TotalBytes: %d", res.TotalBytes)
	}
	if !sawProgress {
		t.Fatal("expected progress callback to fire")
	}

	rawArgs, err := os.ReadFile(argsLog)
	if err != nil {
		t.Fatalf("read args log: %v", err)
	}
	argStr := string(rawArgs)
	for _, want := range []string{"--paths\ntemp:", "--paths\nhome:", "--audio-format\nmp3", "--continue", "--limit-rate\n256000", "https://1.1.1.1/watch?v=abc123"} {
		if !strings.Contains(argStr, want) {
			t.Fatalf("expected fake yt-dlp args to contain %q, got:\n%s", want, argStr)
		}
	}

	// Staging temp dir must be cleaned up so no .part files linger...
	downloadsDir, err := v.InternalDir(".magneto-downloads")
	if err != nil {
		t.Fatalf("InternalDir: %v", err)
	}
	leftovers, err := os.ReadDir(downloadsDir)
	if err != nil {
		t.Fatalf("ReadDir staging: %v", err)
	}
	if len(leftovers) != 0 {
		t.Fatalf("expected staging dir to be cleaned up, found %d entries", len(leftovers))
	}
}
