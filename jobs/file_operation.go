package jobs

import (
	"context"
	"errors"
	"time"

	"go.laravel.com/cache"
	"go.laravel.com/queue"

	"app/actions"
	"app/services"
	"app/vault"
)

type FileOperation struct {
	Policy                     ProcessTransfer
	Key, Path, Version         string
	Extract, Approved, Checked bool
}

type FileResult struct {
	State, Message, Extracted string
}

func (j FileOperation) JobOptions() queue.Options { return j.Policy.JobOptions() }

func (j FileOperation) finish(ctx context.Context, r FileResult) error {
	return cache.Put(ctx, j.Key, r, 30*time.Minute)
}

func (j FileOperation) Failed(ctx context.Context, _ error) error {
	return j.finish(ctx, FileResult{State: "failed", Message: "Operation interrupted. Try again."})
}

func (j FileOperation) Handle(ctx context.Context) error {
	state, ok, err := cache.Get[FileResult](ctx, j.Key)
	if err != nil || !ok || state.State != "pending" {
		return err
	}
	v := services.From(ctx).Vault
	abs, _, err := v.Resolve(j.Path)
	unchanged := func() bool {
		current, err := vault.FileVersion(abs)
		return err == nil && current == j.Version
	}
	if err != nil || !unchanged() {
		return j.finish(ctx, FileResult{State: "failed", Message: "File changed. Review it again."})
	}
	if !j.Checked {
		err = actions.CheckContent(ctx, abs, j.Approved)
	}
	var path string
	if err == nil && j.Extract {
		path, err = v.ExtractChecked(ctx, j.Path, func(staged string) error {
			if err := actions.CheckContent(ctx, staged, j.Approved); err != nil {
				return err
			}
			if !unchanged() {
				return actions.ErrUnverified
			}
			return nil
		})
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if !unchanged() {
		err = actions.ErrUnverified
	}
	if errors.Is(err, actions.ErrSegmented) {
		return j.finish(ctx, FileResult{State: "review"})
	}
	if err != nil {
		msg := "Could not verify or extract this file."
		if errors.Is(err, actions.ErrUnverified) || errors.Is(err, vault.ErrLowDiskSpace) || errors.Is(err, vault.ErrArchiveLimit) || errors.Is(err, vault.ErrUnsupportedArchive) {
			msg = err.Error()
		}
		return j.finish(ctx, FileResult{State: "failed", Message: msg})
	}
	return j.finish(ctx, FileResult{State: "ready", Extracted: path})
}
