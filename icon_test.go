package main

import (
	"bytes"
	"encoding/binary"
	"image/png"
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
		if path == "/icon.png" || path == "/icon-512.png" {
			d, err := png.DecodeConfig(bytes.NewReader(w.Body.Bytes()))
			want := 192
			if path == "/icon-512.png" {
				want = 512
			}
			if err != nil || d.Width != want || d.Height != want {
				t.Fatalf("%s: wrong dimensions: %+v %v", path, d, err)
			}
		}
		if path == "/favicon.ico" {
			b := w.Body.Bytes()
			if len(b) < 6 || binary.LittleEndian.Uint32(b[:4]) != 0x00010000 || binary.LittleEndian.Uint16(b[4:6]) != 3 {
				t.Fatal("ICO does not contain three icon sizes")
			}
			for i, want := range []int{16, 32, 48} {
				at := 6 + i*16
				if len(b) < at+16 || int(b[at]) != want || int(b[at+1]) != want {
					t.Fatalf("ICO size %d missing", want)
				}
			}
		}
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
	if !strings.Contains(w.Body.String(), `<img class="brand-mark" src="/icon.svg?v=red-signal" width="42" height="42" alt=""`) {
		t.Error("header does not use the same icon as the browser")
	}
	for _, link := range []string{`rel="icon" href="/favicon.ico?v=red-signal"`, `type="image/svg+xml" href="/icon.svg?v=red-signal"`, `rel="apple-touch-icon" href="/icon.png?v=red-signal"`} {
		if !strings.Contains(w.Body.String(), link) {
			t.Errorf("missing %s", link)
		}
	}
}
