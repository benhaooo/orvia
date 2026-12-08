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

// Handler 优先从 dir 提供前端资源，dir 为空时回退到二进制内嵌的构建产物；若两者均未构建则返回 nil。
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
		// 每次请求重新读取：服务运行期间 WEB_DIST 目录下的前端产物可能会被重新构建。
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
