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

func TestClamAVSkipsOversizedFilesCleanly(t *testing.T) {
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
		t.Fatalf("expected clean scan with oversized file skipped, got error: %v", err)
	}
	if res.Status != StatusSkipped {
		t.Fatalf("expected incomplete scan when small files pass and large media skipped, got %s (%s)", res.Status, res.Summary)
	}

	// Single oversized file returns StatusSkipped cleanly instead of failing...
	res, err = s.Scan(context.Background(), filepath.Join(bundleDir, "movie.mp4"))
	if err != nil {
		t.Fatalf("expected skipped result for single large file, got error: %v", err)
	}
	if res.Status != StatusSkipped {
		t.Fatalf("expected skipped status, got %s (%s)", res.Status, res.Summary)
	}
}

func handleFakeClamd(conn net.Conn) {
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
	_, _ = conn.Write([]byte("stream: OK\x00"))
}
