// Package web embeds the static Crossing Watch site.
package web

import (
	"embed"
	"net/http"
)

//go:embed index.html manifest.webmanifest sw.js favicon.ico icon.svg icon.png icon-512.png robots.txt sitemap.xml
var assets embed.FS

// Handler serves the same public paths regardless of the repository layout.
func Handler() http.Handler {
	static := http.FileServer(http.FS(assets))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" || r.URL.Path == "/index.html" || r.URL.Path == "/sw.js" {
			w.Header().Set("Cache-Control", "no-cache, must-revalidate")
		}
		static.ServeHTTP(w, r)
	})
}
