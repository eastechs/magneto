package filebundles

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"

	"go.laravel.com/cache"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/handlers/vaultaccess"
	"app/models"
	"app/services"
	"app/vault"
)

type BundleSelection struct {
	Paths []string `json:"paths"`
}

func (f *BundleSelection) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Paths, rule.Required),
	)
}

func selectionKey(r *web.Request, id string) string {
	return fmt.Sprintf("zip:%d:%s", models.CurrentUser(r).ID, id)
}

func Show(r *web.Request) *web.Response {
	q := r.URL.Query()
	if id := q.Get("selection"); id != "" {
		paths, ok, err := cache.Get[[]string](r, selectionKey(r, id))
		if err != nil {
			return web.Fail(err)
		}
		if !ok {
			return web.Abort(http.StatusNotFound)
		}
		return streamBundle(r, paths)
	}
	var requested []string
	for _, key := range []string{"paths", "paths[]"} {
		for _, v := range q[key] {
			if trimmed := strings.TrimSpace(v); trimmed != "" {
				requested = append(requested, trimmed)
			}
		}
	}

	if len(requested) == 0 {
		if single := strings.TrimSpace(q.Get("path")); single != "" {
			requested = []string{single}
		} else if q.Has("path") || len(q) == 0 {
			requested = []string{""}
		} else {
			return web.Abort(http.StatusBadRequest)
		}
	}

	return streamBundle(r, requested)
}

func Store(r *web.Request) *web.Response {
	if strings.Contains(strings.ToLower(r.Header.Get("Content-Type")), "application/json") {
		form, err := r.Validate[BundleSelection]()
		if err != nil {
			return web.Fail(err)
		}
		return streamBundle(r, form.Paths)
	}

	if err := r.ParseForm(); err != nil {
		return web.Abort(http.StatusBadRequest)
	}

	var requested []string
	for _, key := range []string{"paths", "paths[]"} {
		for _, v := range r.PostForm[key] {
			if trimmed := strings.TrimSpace(v); trimmed != "" {
				requested = append(requested, trimmed)
			}
		}
	}
	if len(requested) == 0 {
		return web.Invalid("paths", "Select at least one file or folder to download.")
	}

	// Give browser downloads a GET URL they can request again with Range.
	if r.PostForm.Get("resumable") == "1" {
		var token [16]byte
		if _, err := rand.Read(token[:]); err != nil {
			return web.Fail(err)
		}
		id := hex.EncodeToString(token[:])
		if err := cache.Put(r, selectionKey(r, id), requested, services.From(r).TransferTimeout); err != nil {
			return web.Fail(err)
		}
		return web.Redirect("/files/zip?selection=" + id).WithStatus(http.StatusSeeOther)
	}
	return streamBundle(r, requested)
}

func streamBundle(r *web.Request, requested []string) *web.Response {
	svc := services.From(r)
	cleanPaths := make([]string, 0, len(requested))
	for _, p := range requested {
		absPath, norm, err := svc.Vault.Resolve(p)
		if err != nil {
			return web.Abort(http.StatusBadRequest)
		}
		if _, err := os.Stat(absPath); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return web.Abort(http.StatusNotFound)
			}
			return web.Fail(err)
		}
		cleanPaths = append(cleanPaths, norm)
	}

	if denied := vaultaccess.CheckPending(r, cleanPaths...); denied != nil {
		return denied
	}

	plan, err := svc.Vault.PlanZip(r, cleanPaths)
	if err != nil {
		if errors.Is(err, vault.ErrNotFound) {
			return web.Abort(http.StatusNotFound)
		}
		if errors.Is(err, vault.ErrInvalidPath) {
			return web.Abort(http.StatusBadRequest)
		}
		return web.Fail(err)
	}

	zipName := "magneto-bundle.zip"
	if len(cleanPaths) == 1 {
		if cleanPaths[0] == "" {
			zipName = "magneto-files.zip"
		} else {
			zipName = vault.SanitizeName(path.Base(cleanPaths[0])) + ".zip"
		}
	}

	hash := sha256.New()
	for _, entry := range plan.Entries {
		version, err := vault.FileVersion(entry.AbsPath)
		if err != nil {
			return web.Fail(err)
		}
		fmt.Fprintf(hash, "%q:%s\n", entry.ZipPath, version)
	}
	etag := fmt.Sprintf("\"zip1-%x\"", hash.Sum(nil))
	size := plan.TotalBytes
	start, end := int64(0), size-1
	partial := false
	if raw := r.Header.Get("Range"); r.Method == http.MethodGet && raw != "" && (r.Header.Get("If-Range") == "" || r.Header.Get("If-Range") == etag) && strings.HasPrefix(raw, "bytes=") && !strings.Contains(raw, ",") {
		var ok bool
		start, end, ok = byteRange(strings.TrimPrefix(raw, "bytes="), size)
		if !ok {
			return web.Abort(http.StatusRequestedRangeNotSatisfiable).WithHeader("Content-Range", fmt.Sprintf("bytes */%d", size))
		}
		partial = true
	}
	resp := web.StreamDownload(zipName, func(w io.Writer) error {
		dst := &rangeWriter{Writer: w, skip: start, left: end - start + 1}
		err := svc.Vault.StreamZipPlan(r, plan, dst)
		if errors.Is(err, errRangeDone) {
			return nil
		}
		return err
	})
	if partial {
		resp = resp.WithStatus(http.StatusPartialContent).WithHeader("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, size))
	}
	return resp.WithHeader("Content-Length", strconv.FormatInt(end-start+1, 10)).WithHeader("Accept-Ranges", "bytes").WithHeader("ETag", etag)
}

func byteRange(raw string, size int64) (int64, int64, bool) {
	a, b, ok := strings.Cut(raw, "-")
	if !ok || size <= 0 {
		return 0, 0, false
	}
	if a == "" {
		n, err := strconv.ParseInt(b, 10, 64)
		return size - min(size, n), size - 1, err == nil && n > 0
	}
	start, err := strconv.ParseInt(a, 10, 64)
	if err != nil || start < 0 || start >= size {
		return 0, 0, false
	}
	end := size - 1
	if b != "" {
		end, err = strconv.ParseInt(b, 10, 64)
	}
	return start, min(size-1, end), err == nil && end >= start
}

var errRangeDone = errors.New("range complete")

// Regenerate the prefix to compute ZIP checksums without buffering a second archive.
type rangeWriter struct {
	io.Writer
	skip, left int64
}

func (w *rangeWriter) Write(p []byte) (int, error) {
	skip := min(w.skip, int64(len(p)))
	w.skip -= skip
	p = p[skip:]
	if len(p) == 0 {
		return int(skip), nil
	}
	if w.left == 0 {
		return int(skip), errRangeDone
	}
	n, err := w.Writer.Write(p[:min(w.left, int64(len(p)))])
	w.left -= int64(n)
	if err == nil && n < len(p) {
		err = errRangeDone
	}
	return int(skip) + n, err
}
