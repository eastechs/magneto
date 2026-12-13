package fileshares

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/urls"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"
	"golang.org/x/sys/unix"

	"app/actions"
	"app/handlers/vaultaccess"
	"app/services"
	"app/vault"
)

type CreateShare struct {
	Operation      string `json:"operation"`
	Background     bool   `json:"background"`
	Review         bool   `json:"review"`
	ApproveVersion string `json:"approve_version"`
	Path           string `json:"path"`
	Hours          int    `json:"hours"`
}

func (f *CreateShare) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Path, rule.Required),
		rule.Field(&f.Hours, rule.Min(1), rule.Max(168)),
	)
}

type SharedQuery struct {
	Grant string `json:"grant"`
}
type grant struct {
	Path       string
	Version    string
	Generation int64
	ExpiresAt  int64
}

func Store(r *web.Request) *web.Response {
	form := CreateShare{Hours: 24}
	if err := r.BindInto(&form); err != nil {
		return web.Fail(err)
	}
	if form.Hours == 0 {
		form.Hours = 24
	}
	if form.Hours < 1 || form.Hours > 168 {
		return web.Invalid("hours", "Expiration must be between 1 and 168 hours.")
	}
	if form.Path == "" {
		return web.Invalid("path", "Choose a file to share.")
	}

	absPath, norm, err := services.From(r).Vault.Resolve(form.Path)
	if err != nil || norm == "" {
		return web.Abort(http.StatusBadRequest)
	}
	info, err := os.Lstat(absPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return web.Abort(http.StatusNotFound)
		}
		return web.Fail(err)
	}
	if info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return web.Invalid("path", "Only individual files can be shared directly.")
	}

	// Bind new links to the resolved path even when the request used a folder alias.
	norm, err = services.From(r).Vault.Relative(absPath)
	if err != nil {
		return web.Fail(err)
	}
	generation, allowed, err := actions.ShareGeneration(r, norm)
	if err != nil {
		return web.Fail(err)
	}
	if !allowed {
		return web.Abort(http.StatusNotFound)
	}
	version, err := vault.FileVersion(absPath)
	if err != nil {
		return web.Fail(err)
	}
	review := form.Review && r.URL.Path == "/files/share"
	approved := review && form.ApproveVersion == version
	if review && form.ApproveVersion != "" && !approved {
		return web.Invalid("path", "File changed. Review it again.")
	}
	if form.Background || form.Operation != "" || info.Size() > services.From(r).ScanWindowBytes {
		if resp := vaultaccess.Operation(r, norm, version, form.Operation, false, review, approved); resp != nil {
			return resp
		}
	} else if err := actions.CheckContent(r, absPath, approved); err != nil {
		if review && errors.Is(err, actions.ErrSegmented) {
			return web.JSON(map[string]string{"review_version": version}).WithStatus(http.StatusConflict).WithHeader("Cache-Control", "no-store")
		}
		return web.Invalid("path", err.Error())
	}

	if current, err := vault.FileVersion(absPath); err != nil || current != version {
		return web.Invalid("path", "File changed during scanning. Try again.")
	}
	lifetime := time.Duration(form.Hours) * time.Hour
	now := date.Now(r)
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return web.Fail(err)
	}
	id := hex.EncodeToString(nonce[:])
	signed, err := urls.TemporarySignedURL(r, "/shared/download", lifetime, url.Values{"grant": {id}})
	if err != nil {
		return web.Fail(err)
	}
	if _, err := db.Table("file_shares").WhereLt("expires_at", now.Unix()).Delete(r); err != nil {
		return web.Fail(err)
	}
	err = db.Table("file_shares").Insert(r, db.Values{"grant_id": id, "path": norm, "path_key": vault.SharePathKey(norm), "version": version, "generation": generation, "expires_at": now.Add(lifetime).Unix()})
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(map[string]any{"url": signed, "expires_at": now.Add(lifetime).Format(time.RFC3339)}).WithHeader("Cache-Control", "no-store")
}

func Show(r *web.Request) *web.Response {
	var q SharedQuery
	if err := r.QueryInto(&q); err != nil || len(q.Grant) != 32 {
		return web.Abort(http.StatusNotFound)
	}
	rows, err := db.Table("file_shares").Select("path", "version", "generation", "expires_at").WhereEq("grant_id", q.Grant).Get[grant](db.Writer(r))
	if err != nil {
		return web.Fail(err)
	}
	if len(rows) == 0 || rows[0].ExpiresAt <= date.Now(r).Unix() {
		return web.Abort(http.StatusNotFound)
	}
	g := rows[0]
	abs, norm, err := services.From(r).Vault.Resolve(g.Path)
	if err != nil || norm == "" {
		return web.Abort(http.StatusNotFound)
	}
	generation, allowed, err := actions.ShareGeneration(r, norm)
	if err != nil {
		return web.Fail(err)
	}
	if !allowed || g.Generation != generation {
		return web.Abort(http.StatusNotFound)
	}
	file, err := os.OpenFile(abs, os.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}
	version, err := vault.Version(file)
	if err != nil || version != g.Version {
		file.Close()
		return web.Abort(http.StatusNotFound)
	}
	return web.WrapHandler(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		defer file.Close()
		name := filepath.Base(abs)
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("ETag", `"`+version+`"`)
		http.ServeContent(w, req, name, time.Time{}, file)
	}))(r).WithHeader("Cache-Control", "private, no-store").WithHeader("Referrer-Policy", "no-referrer")
}

func Destroy(r *web.Request) *web.Response {
	var q struct {
		Path string `json:"path"`
	}
	if err := r.QueryInto(&q); err != nil {
		return web.Fail(err)
	}
	v := services.From(r).Vault
	abs, norm, err := v.Resolve(q.Path)
	if err != nil || norm == "" {
		return web.Abort(http.StatusBadRequest)
	}
	canonical, err := v.Relative(abs)
	if err != nil {
		return web.Fail(err)
	}
	if _, err := db.Table("file_shares").WhereEq("path_key", vault.SharePathKey(canonical)).Delete(r); err != nil {
		return web.Fail(err)
	}
	return web.NoContent()
}
