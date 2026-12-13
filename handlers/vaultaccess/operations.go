package vaultaccess

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"time"

	"go.laravel.com/cache"
	"go.laravel.com/queue"
	"go.laravel.com/web"

	"app/actions"
	"app/jobs"
	"app/models"
)

// A completed check is usable once by its requester for this operation and file version.
// Poll through the original authenticated endpoint so authorization is checked again.
func Operation(r *web.Request, path, version, id string, extract, review, approved bool) *web.Response {
	policy := jobs.NewProcessTransfer(r, 0)
	binding := fmt.Sprintf("%d:%s:%q:%s:%t", models.CurrentUser(r).ID, r.URL.Path, path, version, review)
	keyFor := func(token string) string { return fmt.Sprintf("file-op:%x", sha256.Sum256([]byte(binding+":"+token))) }
	pending := func() *web.Response {
		return web.JSON(map[string]string{"operation": id}).WithStatus(http.StatusAccepted).WithHeader("Cache-Control", "no-store").WithHeader("Retry-After", "2")
	}
	checked := false
	if id != "" {
		key := keyFor(id)
		result, ok, err := cache.Get[jobs.FileResult](r, key)
		if err != nil {
			return web.Fail(err)
		}
		if !ok {
			return web.Invalid("path", "File changed or operation expired. Try again.")
		}
		switch result.State {
		case "pending":
			return pending()
		case "failed":
			return web.Invalid("path", result.Message)
		case "review":
			if !review {
				return web.Invalid("path", actions.ErrSegmented.Error())
			}
			if !approved {
				return web.JSON(map[string]string{"review_version": version, "operation": id}).WithStatus(http.StatusConflict).WithHeader("Cache-Control", "no-store")
			}
			checked = true
		case "ready":
		default:
			return web.Invalid("path", "Invalid operation.")
		}
		claimed, err := cache.Add(r, key+":claimed", true, 31*time.Minute)
		if err != nil {
			return web.Fail(err)
		}
		if !claimed {
			return web.Invalid("path", "This operation has already finished.")
		}
		if !extract {
			return nil
		}
		if !checked {
			return web.JSON(map[string]string{"extracted_path": result.Extracted})
		}
	}
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return web.Fail(err)
	}
	id = hex.EncodeToString(nonce[:])
	job := jobs.FileOperation{Policy: policy, Key: keyFor(id), Path: path, Version: version, Extract: extract, Approved: approved, Checked: checked}
	if err := cache.Put(r, job.Key, jobs.FileResult{State: "pending"}, time.Duration(policy.TimeoutNS)*time.Duration(policy.Tries)+time.Hour); err != nil {
		return web.Fail(err)
	}
	if _, err := queue.Dispatch(r, job); err != nil {
		return web.Fail(err)
	}
	return pending()
}
