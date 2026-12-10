package actions

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
	"app/services"
	"app/vault"
)

var ErrReleaseConflict = errors.New("original path occupied")

const (
	pending = "pending"
	held    = "held"
	retired = "retired"
	missing = "missing"
)

func openEntries(ctx context.Context, id int64) ([]models.QuarantineEntry, error) {
	return model.Query[models.QuarantineEntry]().WhereEq("transfer_id", id).WhereIn("state", []string{pending, held, missing}).OrderBy("id").Get(db.Writer(ctx))
}

// An unversioned link predates the first quarantine. Retired entries continue
// to invalidate it even if a different file later occupies the same path.
func ShareGeneration(ctx context.Context, rel string) (int64, bool, error) {
	v := services.From(ctx).Vault
	ancestors, err := v.ShareAncestors(rel)
	if err != nil {
		return 0, false, err
	}
	keys := make([]string, 0, len(ancestors))
	for _, a := range ancestors {
		keys = append(keys, vault.SharePathKey(a))
	}
	rows, err := model.Query[models.QuarantineEntry]().WhereIn("path_key", keys).OrderByDesc("id").Get(db.Writer(ctx))
	if err != nil {
		return 0, false, err
	}
	var generation int64
	for _, row := range rows {
		for _, name := range ancestors {
			if row.PathKey != vault.SharePathKey(name) {
				continue
			}
			same, err := v.SameSharePath(name, row.OriginalPath)
			if err != nil {
				return 0, false, err
			}
			if same {
				if row.State != retired {
					return 0, false, nil
				}
				generation = max(generation, row.ID)
				break
			}
		}
	}
	return generation, true, nil
}

func payloadRoots(t *models.Transfer) []string {
	var roots []string
	for _, p := range []*string{t.DestinationPath, t.ExtractedPath} {
		if p != nil && *p != "" {
			roots = append(roots, vault.NormalizeRel(*p))
		}
	}
	sort.Strings(roots)
	if len(roots) == 2 && (roots[0] == roots[1] || strings.HasPrefix(roots[1], roots[0]+"/")) {
		return roots[:1]
	}
	return roots
}

// Record the revocation before moving any bytes. A retry recognizes files
// already moved to their entry ID after an interrupted filesystem operation.
func recordDetection(ctx context.Context, t *models.Transfer) ([]models.QuarantineEntry, error) {
	var entries []models.QuarantineEntry
	err := db.Transaction(ctx, func(tx context.Context) error {
		t.Status = models.TransferQuarantined
		if err := model.Save(tx, t); err != nil {
			return err
		}
		var err error
		entries, err = openEntries(tx, t.ID)
		if err != nil || len(entries) != 0 {
			return err
		}
		for _, rel := range payloadRoots(t) {
			if rel == "" {
				return vault.ErrInvalidPath
			}
			canonical := rel
			v := services.From(ctx).Vault
			if abs, _, err := v.Resolve(rel); err == nil {
				if resolved, err := v.Relative(abs); err == nil && resolved != "" {
					canonical = resolved
				}
			}
			e := models.QuarantineEntry{TransferID: t.ID, OriginalPath: canonical, PathKey: vault.SharePathKey(canonical), State: pending}
			if err := model.Create(tx, &e); err != nil {
				return err
			}
			entries = append(entries, e)
		}
		return nil
	})
	return entries, err
}

func holdPayload(ctx context.Context, t *models.Transfer) ([]models.QuarantineEntry, error) {
	entries, err := recordDetection(ctx, t)
	if err != nil {
		return nil, err
	}
	return movePending(ctx, entries)
}

func movePending(ctx context.Context, entries []models.QuarantineEntry) ([]models.QuarantineEntry, error) {
	v := services.From(ctx).Vault
	var failures []error
	for i := range entries {
		e := &entries[i]
		if e.State != pending {
			continue
		}
		err := v.Hold(e.ID, e.OriginalPath)
		switch {
		case err == nil:
			e.State = held
		case errors.Is(err, os.ErrNotExist):
			e.State = missing
		default:
			failures = append(failures, fmt.Errorf("isolate %q: %w", e.OriginalPath, err))
			continue
		}
		if err := model.Save(ctx, e); err != nil {
			return nil, err
		}
	}
	return entries, errors.Join(failures...)
}

func QuarantineTransfer(ctx context.Context, t *models.Transfer) error {
	unlock, err := services.From(ctx).Vault.QuarantineLock(t.ID)
	if err != nil {
		// Even a filesystem lock error must not leave existing links usable.
		_, recordErr := recordDetection(ctx, t)
		return errors.Join(err, recordErr)
	}
	defer unlock()
	_, err = holdPayload(ctx, t)
	return err
}

// Reload under the lock so another request cannot retry or remove a transfer
// using a status read before its scan completed.
func LockTransfer(ctx context.Context, t *models.Transfer) (func(), error) {
	unlock, err := services.From(ctx).Vault.QuarantineLock(t.ID)
	if err != nil {
		return nil, err
	}
	*t, err = model.Find[models.Transfer](db.Writer(ctx), t.ID)
	if err != nil {
		unlock()
		return nil, err
	}
	return unlock, nil
}

func RescanTransfer(ctx context.Context, t *models.Transfer) error {
	v := services.From(ctx).Vault
	unlock, err := LockTransfer(ctx, t)
	if err != nil {
		return err
	}
	defer unlock()
	if t.IsActive() {
		return errors.New("transfer is still active")
	}
	if t.Status != models.TransferQuarantined {
		if err := ScanTransfer(ctx, t); err != nil {
			return err
		}
		if t.ScanStatus == models.ScanInfected {
			_, err := holdPayload(ctx, t)
			return err
		}
		return model.Save(ctx, t)
	}
	entries, err := holdPayload(ctx, t)
	if err != nil {
		return err
	}
	if len(entries) == 0 {
		return errors.New("no quarantined payload is available")
	}
	for _, e := range entries {
		if e.State == missing {
			return fmt.Errorf("quarantined payload %q is missing", e.OriginalPath)
		}
		abs, err := v.HeldPath(e.ID)
		if err != nil {
			return err
		}
		if _, err := os.Stat(abs); err != nil {
			return err
		}
		scanAbsolute(ctx, t, abs)
		if t.ScanStatus != models.ScanClean {
			return model.Save(ctx, t)
		}
	}

	// Preflight every destination before releasing a multi-part transfer.
	for _, e := range entries {
		abs, _, err := v.Resolve(e.OriginalPath)
		if err != nil {
			return err
		}
		if _, err := os.Lstat(abs); err == nil {
			return fmt.Errorf("cannot release %q: %w. Move or rename the existing file, then re-scan", e.OriginalPath, ErrReleaseConflict)
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	var released []models.QuarantineEntry
	err = db.Transaction(ctx, func(tx context.Context) error {
		for _, e := range entries {
			if err := v.ReleaseHeld(e.ID, e.OriginalPath); err != nil {
				return err
			}
			released = append(released, e)
			e.State = retired
			if err := model.Save(tx, &e); err != nil {
				return err
			}
		}
		t.Status = models.TransferCompleted
		return model.Save(tx, t)
	})
	if err != nil {
		for _, e := range released {
			err = errors.Join(err, v.Hold(e.ID, e.OriginalPath))
		}
	}
	return err
}

// DeleteQuarantined requires the transfer lock held by the deletion handler.
func DeleteQuarantined(ctx context.Context, t *models.Transfer) error {
	v := services.From(ctx).Vault
	if t.Status != models.TransferQuarantined {
		return errors.New("transfer is no longer quarantined")
	}
	entries, err := holdPayload(ctx, t)
	if err != nil {
		return err
	}
	for _, e := range entries {
		abs, err := v.HeldPath(e.ID)
		if err != nil {
			return err
		}
		if err := os.RemoveAll(abs); err != nil {
			return err
		}
	}
	return db.Transaction(ctx, func(tx context.Context) error {
		for _, e := range entries {
			e.State = retired
			if err := model.Save(tx, &e); err != nil {
				return err
			}
		}
		return model.Delete(tx, t)
	})
}
