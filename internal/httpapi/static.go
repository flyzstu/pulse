package httpapi

import (
	"embed"
	"io"
	"io/fs"
	"net/http"
	"path"
	"strings"
)

// webFS holds the built PWA. The Dockerfile copies web/dist here before the
// Go build; the committed placeholder keeps `go build` working (and the
// binary API-only) when no frontend build is present.
//
//go:embed all:static
var webFS embed.FS

// StaticHandler serves the embedded SPA with an index.html fallback for
// client-side routes and cache headers that match Vite's asset naming.
func StaticHandler() http.Handler {
	sub, err := fs.Sub(webFS, "static")
	if err != nil {
		return http.NotFoundHandler()
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if name == "" {
			name = "index.html"
		}
		if info, err := fs.Stat(sub, name); err != nil || info.IsDir() {
			// SPA fallback: unknown client-side routes render the app shell.
			name = "index.html"
		}

		switch {
		case strings.HasPrefix(name, "assets/"):
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		case name == "sw.js", name == "manifest.webmanifest", name == "index.html":
			w.Header().Set("Cache-Control", "no-cache")
		}

		file, err := sub.Open(name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer file.Close()
		seeker, ok := file.(io.ReadSeeker)
		if !ok {
			http.NotFound(w, r)
			return
		}
		if info, err := file.Stat(); err == nil {
			// ServeContent handles Content-Type, ETag and Range requests
			// without FileServer's directory redirects.
			http.ServeContent(w, r, name, info.ModTime(), seeker)
			return
		}
		_, _ = io.Copy(w, file)
	})
}
