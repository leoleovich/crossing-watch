package main

import (
	"encoding/binary"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBrowserIcons(t *testing.T) {
	h := (&Store{}).handler()
	for path, mime := range map[string]string{"/favicon.ico": "image/", "/icon.svg": "image/svg+xml", "/icon.png": "image/png", "/icon-512.png": "image/png"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != http.StatusOK || !strings.HasPrefix(w.Header().Get("Content-Type"), mime) {
			t.Fatalf("%s: status %d, content type %q", path, w.Code, w.Header().Get("Content-Type"))
		}
		if path == "/favicon.ico" {
			b := w.Body.Bytes()
			if len(b) < 6 || binary.LittleEndian.Uint32(b[:4]) != 0x00010000 || binary.LittleEndian.Uint16(b[4:6]) != 3 {
				t.Fatal("ICO does not contain three icon sizes")
			}
		}
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
	for _, link := range []string{`rel="icon" href="/favicon.ico?v=train"`, `type="image/svg+xml" href="/icon.svg?v=train"`, `rel="apple-touch-icon" href="/icon.png?v=train"`} {
		if !strings.Contains(w.Body.String(), link) {
			t.Errorf("missing %s", link)
		}
	}
}
