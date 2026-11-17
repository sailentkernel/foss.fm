package httpapi

import (
	"bytes"
	"context"
	"io/fs"
	"net/http"
	"os"
	"strconv"
	"strings"
)

type pageStatusKey struct{}

func servePage(w http.ResponseWriter, r *http.Request, assets http.Handler, status int) {
	if assets == nil {
		http.Error(w, http.StatusText(status), status)
		return
	}
	assets.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), pageStatusKey{}, status)))
}

// Assets serves frontend files and the app shell with the appropriate page status.
func Assets(dir string) http.Handler {
	files := os.DirFS(dir)
	server := http.FileServerFS(files)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		status, _ := r.Context().Value(pageStatusKey{}).(int)
		name := strings.TrimPrefix(r.URL.Path, "/")
		switch {
		case r.Method != http.MethodGet && r.Method != http.MethodHead:
			w.Header().Set("Allow", "GET, HEAD")
			status = http.StatusMethodNotAllowed
		case status == 0:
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
			status = http.StatusNotFound
			if r.URL.Path == "/" {
				status = http.StatusOK
			}
		}
		index, err := fs.ReadFile(files, "index.html")
		if err != nil {
			http.Error(w, "Viewer frontend is unavailable.", http.StatusServiceUnavailable)
			return
		}
		index = bytes.Replace(index, []byte(`name="viewer-page-status" content="200"`),
			[]byte(`name="viewer-page-status" content="`+strconv.Itoa(status)+`"`), 1)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Length", strconv.Itoa(len(index)))
		w.WriteHeader(status)
		if r.Method != http.MethodHead {
			_, _ = w.Write(index)
		}
	})
}
