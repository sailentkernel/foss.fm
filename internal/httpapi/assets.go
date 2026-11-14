package httpapi

import (
	"io/fs"
	"net/http"
	"os"
	"strings"
)

// Assets serves a built frontend when web/dist exists and supports SPA paths.
func Assets(dir string) http.Handler {
	files := os.DirFS(dir)
	server := http.FileServerFS(files)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		name := strings.TrimPrefix(r.URL.Path, "/")
		if name != "" && fs.ValidPath(name) {
			if info, err := fs.Stat(files, name); err == nil && !info.IsDir() {
				server.ServeHTTP(w, r)
				return
			}
		}
		if strings.HasPrefix(name, "assets/") {
			http.NotFound(w, r)
			return
		}
		http.ServeFileFS(w, r, files, "index.html")
	})
}
