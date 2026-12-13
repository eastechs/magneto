package scanner

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestVirusTotalScannerCleanUnknownAndInfected(t *testing.T) {
	tmpDir := t.TempDir()
	cleanPath := filepath.Join(tmpDir, "clean.bin")
	badPath := filepath.Join(tmpDir, "bad.bin")
	if err := os.WriteFile(cleanPath, []byte("clean-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(badPath, []byte("bad-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}

	badSum := sha256.Sum256([]byte("bad-bytes"))
	badHex := hex.EncodeToString(badSum[:])

	vt := NewVirusTotal("test-key")
	vt.client = &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			if req.Header.Get("x-apikey") != "test-key" {
				return &http.Response{StatusCode: http.StatusUnauthorized, Body: io.NopCloser(strings.NewReader(""))}, nil
			}
			if strings.HasSuffix(req.URL.Path, "/"+badHex) {
				body := `{"data":{"attributes":{"last_analysis_stats":{"malicious":12,"suspicious":2}}}}`
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
			}
			return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader("{}"))}, nil
		}),
	}

	res, err := vt.Scan(context.Background(), cleanPath)
	if err != nil {
		t.Fatalf("expected skipped scan for unknown hash, got err: %v", err)
	}
	if res.Status != StatusSkipped {
		t.Fatalf("expected skipped status, got %s (%s)", res.Status, res.Summary)
	}

	res, err = vt.Scan(context.Background(), badPath)
	if err != nil {
		t.Fatalf("expected infected result without transport error, got: %v", err)
	}
	if res.Status != StatusInfected || len(res.Threats) != 1 {
		t.Fatalf("expected infected with 1 threat, got %+v", res)
	}
}

type fixedScanner struct {
	result Result
	err    error
}

func (s fixedScanner) Name() string                                 { return "fixture" }
func (s fixedScanner) Scan(context.Context, string) (Result, error) { return s.result, s.err }

func TestHybridKeepsDetectionsAndReportsUnavailableEngines(t *testing.T) {
	infected := fixedScanner{result: Result{Status: StatusInfected, Summary: "detected"}}
	failed := fixedScanner{err: io.ErrUnexpectedEOF}
	for _, engines := range [][]Scanner{{failed, infected}, {infected, failed}} {
		got, err := (Multi{scanners: engines}).Scan(t.Context(), "unused")
		if err != nil || got.Status != StatusInfected {
			t.Fatalf("lost detection: %+v, %v", got, err)
		}
	}
	got, err := (Multi{scanners: []Scanner{failed, fixedScanner{result: Result{Status: StatusClean}}}}).Scan(t.Context(), "unused")
	if err == nil || got.Status != StatusFailed {
		t.Fatalf("lost failure: %+v, %v", got, err)
	}
}

func TestPartialHybridCoverageRemainsSkipped(t *testing.T) {
	s := Multi{scanners: []Scanner{fixedScanner{result: Result{Status: StatusClean}}, Noop{}}}
	if result, err := s.Scan(t.Context(), "unused"); err != nil || result.Status != StatusSkipped {
		t.Fatalf("partial coverage: %+v %v", result, err)
	}
}

func TestVirusTotalIncompleteResultsCannotPass(t *testing.T) {
	vt := NewVirusTotal("fixture")
	vt.client.Transport = roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("{}"))}, nil
	})
	if _, _, known, err := vt.lookupHash(t.Context(), "fixture"); err == nil || known {
		t.Fatal("empty response treated as known clean file")
	}
}

func TestHybridSegmentedVerdictRequiresCompleteCoverage(t *testing.T) {
	for _, tc := range []struct{ other, want Status }{
		{StatusClean, StatusSegmented},
		{StatusSkipped, StatusPartial},
		{StatusPartial, StatusPartial},
		{StatusInfected, StatusInfected},
	} {
		segmented := fixedScanner{result: Result{Status: StatusSegmented}}
		other := fixedScanner{result: Result{Status: tc.other}}
		for _, engines := range [][]Scanner{{segmented, other}, {other, segmented}} {
			got, err := (Multi{scanners: engines}).Scan(t.Context(), "fixture")
			if err != nil || got.Status != tc.want {
				t.Fatalf("segmented + %s: got %+v, %v", tc.other, got, err)
			}
		}
	}
}
