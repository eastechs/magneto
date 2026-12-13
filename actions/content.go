package actions

import (
	"context"
	"errors"

	"app/scanner"
	"app/services"
)

var ErrUnverified = errors.New("a clean scan is required before extraction or sharing")

var ErrSegmented = errors.New("large files were scanned in sections and need manual review")

func CheckContent(ctx context.Context, abs string, acceptSegments bool) error {
	svc := services.From(ctx)
	result, err := svc.Scanner.Scan(ctx, abs)
	if err != nil {
		return ErrUnverified
	}
	if result.Status == scanner.StatusSegmented {
		if acceptSegments {
			return nil
		}
		return ErrSegmented
	}
	if result.Status == scanner.StatusClean || (result.Status == scanner.StatusSkipped && svc.AllowUnscanned) {
		return nil
	}
	return ErrUnverified
}
