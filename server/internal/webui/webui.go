// Package webui serves the SvelteKit single-page app embedded at build time.
package webui

import (
	"bytes"
	"embed"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"
)

// dist is filled by `make web` (or the Docker build) from web/build.
//
//go:embed all:dist
var dist embed.FS

// Embedded returns the web build compiled into the binary.
func Embedded() fs.FS {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err)
	}
	return sub
}

// Handler serves static files, falling back to index.html for client-side routes.
func Handler(files fs.FS) http.Handler {
	index, err := fs.ReadFile(files, "index.html")
	if err != nil {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "web UI not built: run `make web` before building the server", http.StatusServiceUnavailable)
		})
	}
	fileServer := http.FileServerFS(files)

	serveIndex := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeContent(w, r, "index.html", time.Time{}, bytes.NewReader(index))
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
			return
		}

		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if name == "" || name == "index.html" {
			serveIndex(w, r)
			return
		}

		if info, err := fs.Stat(files, name); err == nil && !info.IsDir() {
			setCacheHeaders(w, name)
			fileServer.ServeHTTP(w, r)
			return
		}

		// Missing build assets must 404 so a stale client never parses HTML as JavaScript.
		if strings.HasPrefix(name, "_app/") || path.Ext(name) != "" {
			http.NotFound(w, r)
			return
		}
		serveIndex(w, r)
	})
}

func setCacheHeaders(w http.ResponseWriter, name string) {
	switch {
	case strings.HasPrefix(name, "_app/immutable/"):
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	case strings.HasPrefix(name, "icons/"):
		w.Header().Set("Cache-Control", "public, max-age=86400")
	default:
		// Service worker, manifest and version.json must be revalidated to pick up new releases.
		w.Header().Set("Cache-Control", "no-cache")
	}
	if strings.HasSuffix(name, ".webmanifest") {
		w.Header().Set("Content-Type", "application/manifest+json")
	}
}
