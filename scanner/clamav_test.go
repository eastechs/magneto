package scanner

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestClamAVScannerCleanAndInfected(t *testing.T) {
	tmpDir := t.TempDir()
	cleanFile := filepath.Join(tmpDir, "clean.txt")
	if err := os.WriteFile(cleanFile, []byte("hello safe world"), 0o644); err != nil {
		t.Fatal(err)
	}

	s := NewClamAV("unix:///run/clamav/clamd.ctl")
	s.dial = func(_ context.Context) (net.Conn, error) {
		clientConn, serverConn := net.Pipe()
		go handleFakeClamd(serverConn)
		return clientConn, nil
	}

	res, err := s.Scan(context.Background(), cleanFile)
	if err != nil {
		t.Fatalf("expected clean scan, got error: %v", err)
	}
	if res.Status != StatusClean {
		t.Fatalf("expected clean status, got %s (%s)", res.Status, res.Summary)
	}

	infectedDir := filepath.Join(tmpDir, "bundle")
	if err := os.MkdirAll(infectedDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(infectedDir, "bad.bin"), []byte("EICAR-TEST-PAYLOAD"), 0o644); err != nil {
		t.Fatal(err)
	}

	res, err = s.Scan(context.Background(), infectedDir)
	if err != nil {
		t.Fatalf("expected infected result without transport error, got: %v", err)
	}
	if res.Status != StatusInfected {
		t.Fatalf("expected infected status, got %s", res.Status)
	}
	if len(res.Threats) != 1 {
		t.Fatalf("expected 1 threat, got %v", res.Threats)
	}
}

func TestClamAVSegmentsLargeFiles(t *testing.T) {
	tmpDir := t.TempDir()
	bundleDir := filepath.Join(tmpDir, "movie")
	if err := os.MkdirAll(bundleDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bundleDir, "subs.srt"), []byte("1\n00:00:01 --> 00:00:02\nHello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bundleDir, "movie.mp4"), bytes.Repeat([]byte("a"), 2048), 0o644); err != nil {
		t.Fatal(err)
	}

	s := NewClamAV("unix:///run/clamav/clamd.ctl")
	s.maxStreamBytes = 1024
	s.dial = func(_ context.Context) (net.Conn, error) {
		clientConn, serverConn := net.Pipe()
		go handleFakeClamd(serverConn)
		return clientConn, nil
	}

	res, err := s.Scan(context.Background(), bundleDir)
	if err != nil {
		t.Fatalf("expected segmented scan, got error: %v", err)
	}
	if res.Status != StatusSegmented {
		t.Fatalf("expected a segmented result for a mix of small and large files, got %s (%s)", res.Status, res.Summary)
	}

	// A standalone large file must also remain unverified.
	res, err = s.Scan(context.Background(), filepath.Join(bundleDir, "movie.mp4"))
	if err != nil {
		t.Fatalf("expected segmented result for single large file, got error: %v", err)
	}
	if res.Status != StatusSegmented {
		t.Fatalf("expected segmented status, got %s (%s)", res.Status, res.Summary)
	}
}

func handleFakeClamd(conn net.Conn) {
	replyToStream(conn, "stream: OK\x00")
}

func replyToStream(conn net.Conn, reply string) {
	defer conn.Close()

	r := bufio.NewReader(conn)
	cmd, err := r.ReadString('\x00')
	if err != nil || cmd != "zINSTREAM\x00" {
		return
	}

	var payload bytes.Buffer
	var lenBuf [4]byte
	for {
		if _, err := io.ReadFull(r, lenBuf[:]); err != nil {
			return
		}
		size := binary.BigEndian.Uint32(lenBuf[:])
		if size == 0 {
			break
		}
		if _, err := io.CopyN(&payload, r, int64(size)); err != nil {
			return
		}
	}

	if bytes.Contains(payload.Bytes(), []byte("EICAR")) {
		_, _ = conn.Write([]byte("stream: Win.Test.EICAR_HDB-1 FOUND\x00"))
		return
	}
	_, _ = conn.Write([]byte(reply))
}

func TestClamAVConfiguredLimit(t *testing.T) {
	f := filepath.Join(t.TempDir(), "sample")
	if err := os.WriteFile(f, make([]byte, 1<<20), 0600); err != nil {
		t.Fatal(err)
	}
	s := New(Config{Driver: "clamav", ClamAVMaxStreamMB: 1}).(*ClamAV)
	calls := 0
	s.dial = func(context.Context) (net.Conn, error) {
		calls++
		client, server := net.Pipe()
		go handleFakeClamd(server)
		return client, nil
	}
	res, err := s.Scan(t.Context(), f)
	if err != nil || res.Status != StatusClean || !strings.Contains(res.Summary, "1048576 bytes") || calls != 1 {
		t.Fatalf("exact limit: %+v, %v, %d streams", res, err, calls)
	}
	if err := os.Truncate(f, (1<<20)+1); err != nil {
		t.Fatal(err)
	}
	res, err = s.Scan(t.Context(), f)
	if err != nil || res.Status != StatusSegmented || calls != 3 || !strings.Contains(res.Summary, "1048577 bytes") {
		t.Fatalf("over limit: %+v, %v, %d streams", res, err, calls)
	}
}

func TestClamAVDaemonLimitsAreUnverified(t *testing.T) {
	f := filepath.Join(t.TempDir(), "sample")
	if err := os.WriteFile(f, []byte("content"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, reply := range []string{"INSTREAM size limit exceeded. ERROR\x00", "stream: Heuristics.Limits.Exceeded.MaxScanSize FOUND\x00"} {
		s := New(Config{Driver: "hybrid", ClamAVMaxStreamMB: 512}).(Multi).scanners[1].(*ClamAV)
		if s.maxStreamBytes != 512<<20 {
			t.Fatal("hybrid scanner ignored stream limit")
		}
		s.dial = func(context.Context) (net.Conn, error) {
			c, d := net.Pipe()
			go replyToStream(d, reply)
			return c, nil
		}
		res, err := s.Scan(t.Context(), f)
		if err != nil || res.Status != StatusSkipped || len(res.Threats) != 0 {
			t.Fatalf("daemon limit %q: %+v, %v", reply, res, err)
		}
	}
}

func TestClamAVChecksLaterSectionsAndOverlap(t *testing.T) {
	for _, offset := range []int{1022, 2700} {
		data := make([]byte, 3000)
		copy(data[offset:], "EICAR")
		f := filepath.Join(t.TempDir(), "large")
		if err := os.WriteFile(f, data, 0600); err != nil {
			t.Fatal(err)
		}
		s := NewClamAV("")
		s.maxStreamBytes = 1024
		s.dial = func(context.Context) (net.Conn, error) {
			c, d := net.Pipe()
			go handleFakeClamd(d)
			return c, nil
		}
		res, err := s.Scan(t.Context(), f)
		if err != nil || res.Status != StatusInfected {
			t.Fatalf("offset %d: %v %v", offset, res, err)
		}
	}
}

func TestClamAVContinuesAfterSectionLimit(t *testing.T) {
	for _, last := range []string{"stream: OK\x00", "stream: Test.Threat FOUND\x00"} {
		file := filepath.Join(t.TempDir(), "large")
		if err := os.WriteFile(file, make([]byte, 1500), 0600); err != nil {
			t.Fatal(err)
		}
		s := NewClamAV("")
		s.maxStreamBytes = 1024
		calls := 0
		s.dial = func(context.Context) (net.Conn, error) {
			c, d := net.Pipe()
			reply := last
			if calls < 2 {
				reply = "stream: Heuristics.Limits.Exceeded.MaxScanSize FOUND\x00"
			}
			calls++
			go replyToStream(d, reply)
			return c, nil
		}
		result, err := s.Scan(t.Context(), file)
		want := StatusPartial
		if strings.Contains(last, "FOUND") {
			want = StatusInfected
		}
		if err != nil || calls < 3 || result.Status != want {
			t.Fatalf("%+v calls=%d err=%v", result, calls, err)
		}
	}
}

func TestClamAVRetriesLargeFileWithSmallerSections(t *testing.T) {
	file := filepath.Join(t.TempDir(), "large")
	if err := os.WriteFile(file, make([]byte, 1500), 0600); err != nil {
		t.Fatal(err)
	}
	s := NewClamAV("")
	s.maxStreamBytes = 1024
	var calls int
	s.dial = func(context.Context) (net.Conn, error) {
		c, d := net.Pipe()
		reply := "stream: OK\x00"
		if calls == 0 {
			reply = "stream: Heuristics.Limits.Exceeded.MaxScanSize FOUND\x00"
		}
		calls++
		go replyToStream(d, reply)
		return c, nil
	}
	result, err := s.Scan(t.Context(), file)
	if err != nil || calls != 5 || result.Status != StatusSegmented || !strings.Contains(result.Summary, "1500 bytes") {
		t.Fatalf("%+v calls=%d err=%v", result, calls, err)
	}
}
