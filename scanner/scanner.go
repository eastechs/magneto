package scanner

import (
	"context"
	"errors"
	"strings"
	"time"
)

type Status string

const (
	StatusClean     Status = "clean"
	StatusInfected  Status = "infected"
	StatusPartial   Status = "partial"
	StatusSegmented Status = "segmented"
	StatusSkipped   Status = "skipped"
	StatusFailed    Status = "failed"
)

type Result struct {
	Status  Status
	Engine  string
	Summary string
	Threats []string
}

type Scanner interface {
	Name() string
	Scan(ctx context.Context, absPath string) (Result, error)
}

type Config struct {
	Driver            string
	ClamAVAddress     string
	ClamAVTimeout     time.Duration
	ClamAVMaxStreamMB int
	VirusTotalAPIKey  string
}

func New(cfg Config) Scanner {
	switch strings.ToLower(strings.TrimSpace(cfg.Driver)) {
	case "", "noop", "disabled", "none":
		return Noop{}
	case "clamav", "clamd":
		return cfg.clamAV()
	case "virustotal", "vt":
		return NewVirusTotal(cfg.VirusTotalAPIKey)
	case "hybrid":
		return Multi{scanners: []Scanner{
			NewVirusTotal(cfg.VirusTotalAPIKey),
			cfg.clamAV(),
		}}
	default:
		return Noop{configuredDriver: cfg.Driver}
	}
}

type Multi struct {
	scanners []Scanner
}

func (m Multi) Name() string {
	names := make([]string, 0, len(m.scanners))
	for _, s := range m.scanners {
		names = append(names, s.Name())
	}
	return strings.Join(names, "+")
}

func (m Multi) Scan(ctx context.Context, absPath string) (Result, error) {
	var summaries []string
	var failures []error
	var partial, segmented, skipped bool

	for _, s := range m.scanners {
		res, err := s.Scan(ctx, absPath)
		if res.Status == StatusInfected {
			res.Engine = m.Name()
			return res, nil
		}
		if err != nil {
			failures = append(failures, err)
			continue
		}
		if res.Summary != "" {
			summaries = append(summaries, "["+s.Name()+"] "+res.Summary)
		}
		switch res.Status {
		case StatusClean:
			continue
		case StatusPartial:
			partial = true
		case StatusSegmented:
			segmented = true
		case StatusSkipped:
			skipped = true
		default:
			failures = append(failures, errors.New(s.Name()+" failed: "+res.Summary))
		}
	}

	if err := errors.Join(failures...); err != nil {
		return Result{Status: StatusFailed, Engine: m.Name(), Summary: err.Error()}, err
	}

	status := StatusClean
	switch {
	case partial || (segmented && skipped):
		status = StatusPartial
	case skipped || len(m.scanners) == 0:
		status = StatusSkipped
	case segmented:
		status = StatusSegmented
	}

	return Result{
		Status:  status,
		Engine:  m.Name(),
		Summary: strings.Join(summaries, " | "),
	}, nil
}

type Noop struct {
	configuredDriver string
}

func (n Noop) Name() string {
	if n.configuredDriver != "" {
		return n.configuredDriver + " (unconfigured)"
	}

	return "noop"
}

func (n Noop) Scan(_ context.Context, _ string) (Result, error) {
	summary := "No threat scanner configured. Set MAGNETO_SCANNER_DRIVER to clamav, virustotal, or hybrid."
	if n.configuredDriver != "" {
		summary = "Scanner driver \"" + n.configuredDriver + "\" is not wired yet; scan skipped."
	}

	return Result{
		Status:  StatusSkipped,
		Engine:  n.Name(),
		Summary: summary,
	}, nil
}
