package torrentinspections

import (
	"net/http"
	"path"

	"github.com/anacrolix/torrent/metainfo"
	"go.laravel.com/web"
)

type InspectTorrent struct {
	File *web.Upload `json:"file"`
}

type FileEntry struct {
	Path   string `json:"path"`
	Length int64  `json:"length"`
}

func Store(r *web.Request) *web.Response {
	form, err := r.Bind[InspectTorrent]()
	if err != nil {
		return web.Fail(err)
	}
	if form.File == nil {
		return web.Abortf(http.StatusUnprocessableEntity, "Upload a .torrent file to inspect.")
	}

	src, err := form.File.Open()
	if err != nil {
		return web.Fail(err)
	}
	defer src.Close()

	mi, err := metainfo.Load(src)
	if err != nil {
		return web.Abortf(http.StatusUnprocessableEntity, "Could not parse .torrent file: %v", err)
	}
	info, err := mi.UnmarshalInfo()
	if err != nil {
		return web.Abortf(http.StatusUnprocessableEntity, "Could not read torrent metadata: %v", err)
	}

	var files []FileEntry
	if info.IsDir() {
		for _, f := range info.UpvertedFiles() {
			files = append(files, FileEntry{
				Path:   path.Join(append([]string{info.BestName()}, f.BestPath()...)...),
				Length: f.Length,
			})
		}
	} else {
		files = append(files, FileEntry{
			Path:   info.BestName(),
			Length: info.Length,
		})
	}

	return web.JSON(map[string]any{
		"name":        info.BestName(),
		"info_hash":   mi.HashInfoBytes().HexString(),
		"total_bytes": info.TotalLength(),
		"files":       files,
	})
}
