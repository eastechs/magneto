package scanner

import (
	"context"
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

func New(driver string) Scanner {
	switch strings.ToLower(strings.TrimSpace(driver)) {
	case "", "noop", "disabled", "none":
		return Noop{}
	default:
		return Noop{configuredDriver: driver}
	}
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
	summary := "No threat scanner configured. Implement scanner.Scanner and set MAGNETO_SCANNER_DRIVER to enable ClamAV or VirusTotal."
	if n.configuredDriver != "" {
		summary = "Scanner driver \"" + n.configuredDriver + "\" is not wired yet; scan skipped."
	}

	return Result{
		Status:  StatusSkipped,
		Engine:  n.Name(),
		Summary: summary,
	}, nil
}
