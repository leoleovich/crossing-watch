package app

import (
	"crossingwatch/internal/web"
	"encoding/json"
	"net/http"
	"strings"
)

func (s *Store) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/debug", s.debugHandler)
	mux.HandleFunc("/api/closure-report", func(w http.ResponseWriter, r *http.Request) { s.reports.submit(w, r, s.nowSeconds()) })
	mux.HandleFunc("/api/forecast", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		n := s.nowSeconds()
		s.mu.RLock()
		v := forecastForDisplay(s.snap, s.lastUsable, n)
		s.mu.RUnlock()
		s.reports.forecast(&v, n)
		json.NewEncoder(w).Encode(v)
	})
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok\n")) })
	mux.HandleFunc("/api/metrics", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		s.mu.RLock()
		defer s.mu.RUnlock()
		json.NewEncoder(w).Encode(s.snap.Stats)
	})
	mux.Handle("/", web.Handler(version))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Keep public JSON accessible but out of search results.
		if strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/health" || r.URL.Query().Get("demo") == "1" {
			w.Header().Set("X-Robots-Tag", "noindex")
		}
		mux.ServeHTTP(w, r)
	})
}
