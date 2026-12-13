package downloader

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/time/rate"
)

type checkpoint struct {
	Resource  [32]byte
	Validator string
	Total     int64
}

func validator(h http.Header) string {
	tag := h.Get("ETag")
	if len(tag) >= 2 && tag[0] == '"' && tag[len(tag)-1] == '"' && !strings.Contains(tag[1:len(tag)-1], `"`) {
		return tag
	}
	if tag == "" {
		modified, err := http.ParseTime(h.Get("Last-Modified"))
		date, dateErr := http.ParseTime(h.Get("Date"))
		if err == nil && dateErr == nil && date.Sub(modified) >= time.Minute {
			return h.Get("Last-Modified")
		}
	}
	return ""
}

// The same validator can describe unrelated resources on different redirects.
func openResponse(client *http.Client, request *http.Request, dir string, id int64) (*http.Response, int64, error) {
	meta := filepath.Join(dir, "http.json")
	part := filepath.Join(dir, "http.part")
	var saved checkpoint
	var offset int64
	data, err := os.ReadFile(meta)
	if err == nil && json.Unmarshal(data, &saved) == nil && saved.Validator != "" {
		if st, err := os.Stat(part); err == nil && st.Size() > 0 && st.Size() < saved.Total {
			offset = st.Size()
		}
	}
	request.Header.Set("Accept-Encoding", "identity")
	for {
		if offset > 0 {
			request.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
			request.Header.Set("If-Range", saved.Validator)
		}
		resp, err := client.Do(request)
		if err != nil {
			return nil, 0, errors.New("download request failed or destination blocked")
		}
		if resp.Request == nil {
			resp.Request = request
		}
		key := sha256.Sum256([]byte(request.URL.String() + "\x00" + resp.Request.URL.String()))
		tag := validator(resp.Header)
		if resp.StatusCode == 206 && offset > 0 {
			want := fmt.Sprintf("bytes %d-%d/%d", offset, saved.Total-1, saved.Total)
			if resp.Header.Get("Content-Range") == want && resp.ContentLength == saved.Total-offset && key == saved.Resource && tag == saved.Validator && resp.Header.Get("Content-Encoding") == "" {
				log.Printf("transfer %d resumed HTTP 206 at byte %d of %d", id, offset, saved.Total)
				return resp, offset, nil
			}
		}
		if offset > 0 && (resp.StatusCode == 416 || resp.StatusCode == 206 || resp.StatusCode == 412) {
			resp.Body.Close()
			offset = 0
			request.Header.Del("Range")
			request.Header.Del("If-Range")
			continue
		}
		if resp.StatusCode == 200 {
			// Discard old bytes before persisting a new representation's validator.
			if err := os.Remove(part); err != nil && !os.IsNotExist(err) {
				resp.Body.Close()
				return nil, 0, err
			}
			if resp.Header.Get("Content-Encoding") != "" {
				tag = ""
			}
			data, _ := json.Marshal(checkpoint{key, tag, resp.ContentLength})
			if err := os.WriteFile(meta, data, 0600); err != nil {
				resp.Body.Close()
				return nil, 0, err
			}
		}
		return resp, 0, nil
	}
}

func (e *MagnetoEngine) Download(ctx context.Context, req Request, report func(Progress)) (Result, error) {
	if req.SourceType == SourceMedia && e.limiter != nil {
		select {
		case e.mediaSlots <- struct{}{}:
		case <-ctx.Done():
			return Result{}, ctx.Err()
		}
		e.reserveMedia(1)
		defer func() { e.reserveMedia(-1); <-e.mediaSlots }()
	}
	dir, err := e.vault.TransferDir(req.TransferID)
	if err != nil {
		return Result{}, err
	}
	req.stage = dir
	if req.TransferID <= 0 {
		defer os.RemoveAll(dir)
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	var last int64
	if e.idle > 0 {
		timer := time.AfterFunc(e.idle, func() { cancel(fmt.Errorf("download stalled for %s", e.idle)) })
		defer timer.Stop()
		next := report
		report = func(p Progress) {
			if p.DownloadedBytes != last {
				last = p.DownloadedBytes
				timer.Reset(e.idle)
			}
			if next != nil {
				next(p)
			}
		}
	}
	result, err := e.download(ctx, req, report)
	if err == nil {
		_ = os.RemoveAll(dir)
	} else if cause := context.Cause(ctx); cause != nil {
		return Result{}, cause
	}
	return result, err
}

// yt-dlp cannot consume Go tokens. Reserve a worker's share while it runs.
func (e *MagnetoEngine) mediaRate() int {
	return max(1, e.downloadLimitKBps*1024/cap(e.mediaSlots))
}
func (e *MagnetoEngine) reserveMedia(delta int) {
	e.mediaMu.Lock()
	defer e.mediaMu.Unlock()
	e.mediaCount += delta
	e.limiter.SetLimit(rate.Limit(max(1, e.downloadLimitKBps*1024-e.mediaCount*e.mediaRate())))
}
