// Package web embeds the static Crossing Watch site.
package web

import (
	"bytes"
	"embed"
	"net/http"
	"time"
)

//go:embed index.html manifest.webmanifest sw.js favicon.ico icon.svg icon.png icon-512.png robots.txt sitemap.xml
var assets embed.FS

// Handler serves the public site and stamps the server's release version into the
// page footer and service worker cache name.
func Handler(version string) http.Handler {
	render := func(name string) []byte {
		body, _ := assets.ReadFile(name) // These two files are required by go:embed.
		return bytes.ReplaceAll(body, []byte("__CW_RELEASE_VERSION__"), []byte(version))
	}
	home, worker := render("index.html"), render("sw.js")
	static := http.FileServer(http.FS(assets))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			w.Header().Set("Cache-Control", "no-cache, must-revalidate")
			http.ServeContent(w, r, "index.html", time.Time{}, bytes.NewReader(home))
		case "/sw.js":
			w.Header().Set("Cache-Control", "no-cache, must-revalidate")
			http.ServeContent(w, r, "sw.js", time.Time{}, bytes.NewReader(worker))
		case "/index.html":
			w.Header().Set("Cache-Control", "no-cache, must-revalidate")
			static.ServeHTTP(w, r)
		default:
			static.ServeHTTP(w, r)
		}
	})
}
