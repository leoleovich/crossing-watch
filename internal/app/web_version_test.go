package app

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPublicWebAssetsMatchServerVersion(t *testing.T) {
	h := (&Store{}).handler()
	for _, tt := range []struct{ path, want string }{
		{"/", "<span>v" + version + "</span>"},
		{"/?ignored=1", "<span>v" + version + "</span>"},
		{"/sw.js", "const CACHE='crossing-watch-v" + version + "'"},
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tt.path, nil))
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), tt.want) ||
			strings.Contains(rec.Body.String(), "__CW_RELEASE_VERSION__") {
			t.Errorf("%s: status %d, expected rendered marker %q", tt.path, rec.Code, tt.want)
		}
		if got := rec.Header().Get("Cache-Control"); !strings.Contains(got, "no-cache") {
			t.Errorf("%s should be revalidated, got %q", tt.path, got)
		}
	}
}
