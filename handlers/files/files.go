package files

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path"
	"sort"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/handlers/vaultaccess"
	"app/models"
	"app/services"
	"app/vault"
)

type BrowseQuery struct {
	Path      string `json:"path"`
	Q         string `json:"q"`
	Sort      string `json:"sort"`
	Dir       string `json:"dir"`
	Permanent bool   `json:"permanent"`
}

type DeleteFiles struct {
	Path  string   `json:"path"`
	Paths []string `json:"paths"`
}

type Breadcrumb struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

func Index(r *web.Request) *web.Response {
	var query BrowseQuery
	_ = r.QueryInto(&query)

	norm := vault.NormalizeRel(query.Path)
	if strings.HasPrefix(norm, "..") {
		return web.Abort(http.StatusBadRequest)
	}

	svc := services.From(r)
	searchQuery := strings.TrimSpace(query.Q)

	var (
		entries []vault.Entry
		err     error
	)

	if searchQuery != "" {
		entries, err = svc.Vault.Search(searchQuery)
	} else {
		absTarget, _, resolveErr := svc.Vault.Resolve(norm)
		if resolveErr != nil {
			return web.Abort(http.StatusBadRequest)
		}
		if info, statErr := os.Stat(absTarget); statErr == nil && !info.IsDir() {
			parent := parentPath(norm)
			if parent != "" {
				return web.RedirectRoute("files.index").WithQuery(url.Values{"path": {parent}})
			}
			return web.RedirectRoute("files.index")
		}
		entries, err = svc.Vault.List(norm)
	}

	if err != nil {
		if errors.Is(err, vault.ErrNotFound) {
			return web.Abort(http.StatusNotFound)
		}
		if errors.Is(err, vault.ErrInvalidPath) {
			return web.Abort(http.StatusBadRequest)
		}
		return web.Fail(err)
	}

	sortBy := query.Sort
	if sortBy != "size" && sortBy != "date" {
		sortBy = "name"
	}
	sortDir := query.Dir
	if sortDir != "desc" {
		sortDir = "asc"
	}
	sortEntries(entries, sortBy, sortDir)

	if strings.HasPrefix(r.URL.Path, "/api/") {
		return web.JSON(map[string]any{
			"current_path": norm,
			"parent_path":  parentPath(norm),
			"entries":      entries,
			"search":       searchQuery,
			"sort":         sortBy,
			"dir":          sortDir,
		})
	}

	return inertia.Render("Files/Index", inertia.Props{
		"currentPath": norm,
		"parentPath":  parentPath(norm),
		"breadcrumbs": buildBreadcrumbs(norm),
		"entries":     entries,
		"search":      searchQuery,
		"sort":        sortBy,
		"dir":         sortDir,
	})
}

func Destroy(r *web.Request) *web.Response {
	var query BrowseQuery
	_ = r.QueryInto(&query)

	var paths []string
	if query.Path != "" {
		paths = []string{query.Path}
	} else {
		var body DeleteFiles
		if err := r.BindInto(&body); err != nil {
			return web.Fail(err)
		}
		if body.Path != "" {
			paths = append(paths, body.Path)
		}
		paths = append(paths, body.Paths...)
	}

	if len(paths) == 0 {
		return web.Invalid("path", "Choose at least one item to delete.")
	}

	svc := services.From(r)
	if denied := vaultaccess.CheckPending(r, paths...); denied != nil {
		return denied
	}

	user := models.CurrentUser(r)
	useTrash := user != nil && user.TrashEnabled && !query.Permanent
	var redirectParent string
	deleted := 0

	for _, raw := range paths {
		norm := vault.NormalizeRel(raw)
		if norm == "" || strings.HasPrefix(norm, "..") {
			return web.Invalid("path", "Cannot delete the storage root.")
		}

		if useTrash {
			entry, err := svc.Vault.MoveToTrash(norm)
			if err != nil {
				if errors.Is(err, vault.ErrNotFound) {
					if len(paths) == 1 {
						return web.Abort(http.StatusNotFound)
					}
					continue
				}
				return web.Fail(err)
			}
			now := date.Now(r)
			record := models.TrashItem{
				UserID:       user.ID,
				OriginalPath: entry.OriginalPath,
				Name:         entry.Name,
				TrashKey:     entry.TrashKey,
				IsDir:        entry.IsDir,
				SizeBytes:    entry.SizeBytes,
				DeletedAt:    now,
				ExpiresAt:    now.Add(14 * 24 * time.Hour),
			}
			if err := model.Create(r, &record); err != nil {
				_, _ = svc.Vault.RestoreFromTrash(entry.TrashKey, entry.OriginalPath)
				return web.Fail(err)
			}
		} else {
			if err := svc.Vault.Delete(norm); err != nil {
				if errors.Is(err, vault.ErrNotFound) {
					if len(paths) == 1 {
						return web.Abort(http.StatusNotFound)
					}
					continue
				}
				return web.Fail(err)
			}
		}

		if deleted == 0 {
			redirectParent = parentPath(norm)
		}
		deleted++
	}

	if strings.HasPrefix(r.URL.Path, "/api/") {
		return web.JSON(map[string]any{"deleted": deleted, "trashed": useTrash})
	}

	if useTrash {
		if deleted == 1 {
			inertia.Flash(r, "toast", fmt.Sprintf("Moved %q to Trash (kept for 14 days).", path.Base(vault.NormalizeRel(paths[0]))))
		} else {
			inertia.Flash(r, "toast", fmt.Sprintf("Moved %d items to Trash (kept for 14 days).", deleted))
		}
	} else {
		if deleted == 1 {
			inertia.Flash(r, "toast", fmt.Sprintf("Permanently deleted %q.", path.Base(vault.NormalizeRel(paths[0]))))
		} else {
			inertia.Flash(r, "toast", fmt.Sprintf("Permanently deleted %d items.", deleted))
		}
	}

	if redirectParent != "" {
		return web.RedirectRoute("files.index").WithQuery(url.Values{"path": {redirectParent}})
	}

	return web.RedirectRoute("files.index")
}

func sortEntries(entries []vault.Entry, sortBy, sortDir string) {
	desc := sortDir == "desc"
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].IsDir != entries[j].IsDir {
			return entries[i].IsDir
		}

		var less bool
		switch sortBy {
		case "size":
			if entries[i].Size != entries[j].Size {
				less = entries[i].Size < entries[j].Size
			} else {
				less = strings.ToLower(entries[i].Name) < strings.ToLower(entries[j].Name)
			}
		case "date":
			if !entries[i].ModTime.Equal(entries[j].ModTime) {
				less = entries[i].ModTime.Before(entries[j].ModTime)
			} else {
				less = strings.ToLower(entries[i].Name) < strings.ToLower(entries[j].Name)
			}
		default:
			less = strings.ToLower(entries[i].Name) < strings.ToLower(entries[j].Name)
		}

		if desc {
			return !less
		}
		return less
	})
}

func buildBreadcrumbs(norm string) []Breadcrumb {
	crumbs := []Breadcrumb{{Name: "Your Files", Path: ""}}
	if norm == "" {
		return crumbs
	}

	parts := strings.Split(norm, "/")
	acc := ""
	for _, part := range parts {
		if acc == "" {
			acc = part
		} else {
			acc += "/" + part
		}
		crumbs = append(crumbs, Breadcrumb{Name: part, Path: acc})
	}

	return crumbs
}

func parentPath(norm string) string {
	if norm == "" {
		return ""
	}
	dir := path.Dir(norm)
	if dir == "." {
		return ""
	}

	return dir
}
