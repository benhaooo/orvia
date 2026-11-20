// Package web serves the built web app (apps/web/dist, copied into web/static when the binary is built):
// hashed assets with long caching, and index.html for every other non-API GET (client-side routes).
package web

import (
	"embed"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path"
	"strings"
)

//go:embed all:static
var embedded embed.FS

// Handler serves the app from dir, or from the copy embedded in the binary when dir is empty.
// It returns nil when there is no built app.
func Handler(dir string) http.Handler {
	var files fs.FS
	if dir != "" {
		files = os.DirFS(dir)
	} else {
		sub, err := fs.Sub(embedded, "static")
		if err != nil {
			return nil
		}
		files = sub
	}
	if _, err := fs.Stat(files, "index.html"); err != nil {
		slog.Warn("web app not built; only the API is served")
		return nil
	}
	static := http.FileServerFS(files)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.NotFound(w, r)
			return
		}
		p := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if strings.HasPrefix(p, "assets/") {
			w.Header().Set("cache-control", "public, max-age=31536000, immutable")
			static.ServeHTTP(w, r)
			return
		}
		if p != "" && p != "index.html" {
			if st, err := fs.Stat(files, p); err == nil && !st.IsDir() {
				w.Header().Set("cache-control", "public, max-age=3600")
				static.ServeHTTP(w, r)
				return
			}
		}
		// Read each time: a WEB_DIST directory may be rebuilt while the server runs.
		index, err := fs.ReadFile(files, "index.html")
		if err != nil {
			http.Error(w, "web app not built", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("cache-control", "no-cache")
		w.Header().Set("content-type", "text/html; charset=utf-8")
		_, _ = w.Write(index)
	})
}
