package scanner

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const defaultVirusTotalBaseURL = "https://www.virustotal.com/api/v3"

type VirusTotal struct {
	apiKey  string
	baseURL string
	client  *http.Client
}

func NewVirusTotal(apiKey string) *VirusTotal {
	return &VirusTotal{
		apiKey:  strings.TrimSpace(apiKey),
		baseURL: defaultVirusTotalBaseURL,
		client:  &http.Client{Timeout: 30 * time.Second},
	}
}

func (v *VirusTotal) Name() string {
	return "virustotal"
}

func (v *VirusTotal) Scan(ctx context.Context, absPath string) (Result, error) {
	if v.apiKey == "" {
		return Result{
			Status:  StatusSkipped,
			Engine:  v.Name(),
			Summary: "VirusTotal API key not configured (set MAGNETO_VIRUSTOTAL_API_KEY).",
		}, nil
	}

	files, err := collectFiles(absPath)
	if err != nil {
		return Result{Status: StatusFailed, Engine: v.Name()}, fmt.Errorf("virustotal walk: %w", err)
	}

	var threats []string
	var unknownCount int

	for _, filePath := range files {
		if err := ctx.Err(); err != nil {
			return Result{Status: StatusFailed, Engine: v.Name()}, err
		}

		sum, err := hashFileSHA256(filePath)
		if err != nil {
			return Result{Status: StatusFailed, Engine: v.Name(), Summary: err.Error()}, err
		}

		malicious, suspicious, known, err := v.lookupHash(ctx, sum)
		if err != nil {
			return Result{Status: StatusFailed, Engine: v.Name(), Summary: err.Error()}, err
		}
		if !known {
			unknownCount++
			continue
		}
		if malicious > 0 {
			threats = append(threats, fmt.Sprintf("%s: %d malicious (%d suspicious) engines on VirusTotal", filepath.Base(filePath), malicious, suspicious))
		}
	}

	if len(threats) > 0 {
		return Result{
			Status:  StatusInfected,
			Engine:  v.Name(),
			Summary: strings.Join(threats, "; "),
			Threats: threats,
		}, nil
	}

	summary := fmt.Sprintf("Checked %d file hash(es) on VirusTotal; 0 flagged.", len(files))
	if unknownCount > 0 {
		summary = fmt.Sprintf("Checked %d file hash(es) on VirusTotal (%d unknown hash, 0 flagged).", len(files), unknownCount)
	}

	return Result{
		Status:  StatusClean,
		Engine:  v.Name(),
		Summary: summary,
	}, nil
}

type vtFileResponse struct {
	Data struct {
		Attributes struct {
			LastAnalysisStats struct {
				Malicious  int `json:"malicious"`
				Suspicious int `json:"suspicious"`
			} `json:"last_analysis_stats"`
		} `json:"attributes"`
	} `json:"data"`
}

func (v *VirusTotal) lookupHash(ctx context.Context, sha256Hex string) (malicious int, suspicious int, known bool, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, v.baseURL+"/files/"+sha256Hex, nil)
	if err != nil {
		return 0, 0, false, err
	}
	req.Header.Set("x-apikey", v.apiKey)
	req.Header.Set("Accept", "application/json")

	resp, err := v.client.Do(req)
	if err != nil {
		return 0, 0, false, fmt.Errorf("virustotal request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return 0, 0, false, nil
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		return 0, 0, false, errors.New("virustotal rate limit exceeded")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return 0, 0, false, fmt.Errorf("virustotal returned HTTP %d", resp.StatusCode)
	}

	var decoded vtFileResponse
	if err := json.NewDecoder(resp.Body).Decode(&decoded); err != nil {
		return 0, 0, false, fmt.Errorf("decode virustotal response: %w", err)
	}

	stats := decoded.Data.Attributes.LastAnalysisStats
	return stats.Malicious, stats.Suspicious, true, nil
}

func hashFileSHA256(absPath string) (string, error) {
	f, err := os.Open(absPath)
	if err != nil {
		return "", err
	}
	defer f.Close()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}

	return hex.EncodeToString(h.Sum(nil)), nil
}

func collectFiles(absPath string) ([]string, error) {
	info, err := os.Stat(absPath)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return []string{absPath}, nil
	}

	var files []string
	err = filepath.WalkDir(absPath, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() || d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		files = append(files, p)
		return nil
	})
	return files, err
}
