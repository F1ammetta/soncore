// Package webui serves the compiled Svelte UI from memory.
//
// `dist/` is produced by `make web` (Vite build). A placeholder index.html is
// committed so the binary works before the UI exists; the server then serves a
// page that says so instead of a 404.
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

//go:embed all:dist
var assets embed.FS

// Handler returns the SPA handler. It must be mounted last: any route that
// matches /rest, /api or /healthz has to win, or the API disappears behind
// index.html.
func Handler() (http.Handler, error) {
	sub, err := fs.Sub(assets, "dist")
	if err != nil {
		return nil, err
	}
	files := http.FileServer(http.FS(sub))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.NotFound(w, r)
			return
		}

		name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if name == "" {
			name = "index.html"
		}

		if st, err := fs.Stat(sub, name); err == nil && !st.IsDir() {
			setCacheHeaders(w, name)
			files.ServeHTTP(w, r)
			return
		}

		// SPA fallback: unknown paths render the app shell.
		page, err := fs.ReadFile(sub, "index.html")
		if err != nil {
			http.Error(w, "web UI not built", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeContent(w, r, "index.html", time.Time{}, bytes.NewReader(page))
	}), nil
}

// Avatar returns a square PNG for Subsonic getAvatar. Soncore does not model
// per-user images, so every account gets the app icon instead of a 404 that
// some clients render as a broken image.
func Avatar() ([]byte, bool) {
	for _, name := range []string{"icons/icon-180.png", "icons/icon-192.png", "icons/icon-512.png"} {
		if b, err := fs.ReadFile(assets, "dist/"+name); err == nil {
			return b, true
		}
	}
	return nil, false
}

// setCacheHeaders gives Vite's content-hashed assets a one-year immutable
// cache and keeps HTML revalidated, so a rebuilt binary is picked up.
func setCacheHeaders(w http.ResponseWriter, name string) {
	if strings.HasSuffix(name, ".html") || name == "index.html" {
		w.Header().Set("Cache-Control", "no-cache")
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
}
