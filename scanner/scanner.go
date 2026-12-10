package scanner

import (
	"context"
	"errors"
	"strings"
)

type Status string

const (
	StatusClean    Status = "clean"
	StatusInfected Status = "infected"
	StatusSkipped  Status = "skipped"
	StatusFailed   Status = "failed"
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
	Driver           string
	ClamAVAddress    string
	VirusTotalAPIKey string
}

func New(cfg Config) Scanner {
	switch strings.ToLower(strings.TrimSpace(cfg.Driver)) {
	case "", "noop", "disabled", "none":
		return Noop{}
	case "clamav", "clamd":
		return NewClamAV(cfg.ClamAVAddress)
	case "virustotal", "vt":
		return NewVirusTotal(cfg.VirusTotalAPIKey)
	case "hybrid":
		return Multi{scanners: []Scanner{
			NewVirusTotal(cfg.VirusTotalAPIKey),
			NewClamAV(cfg.ClamAVAddress),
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
	anyClean := false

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
			anyClean = true
		case StatusSkipped:
		default:
			failures = append(failures, errors.New(s.Name()+" failed: "+res.Summary))
		}
	}

	if err := errors.Join(failures...); err != nil {
		return Result{Status: StatusFailed, Engine: m.Name(), Summary: err.Error()}, err
	}

	status := StatusSkipped
	if anyClean {
		status = StatusClean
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
