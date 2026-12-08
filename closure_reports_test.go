package main

import (
	"crypto/ed25519"
	"encoding/base64"
	"fmt"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

func TestClosureReportsInMemoryAndProtectedDebug(t *testing.T) {
	pub, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	reports := newClosureReports(base64.RawURLEncoding.EncodeToString(pub))
	const n = 1796742000
	live := Snapshot{Mode: "live", Fetched: n, Windows: map[string][]Window{"serpentine": {{Start: n + 10, End: n + 80, Trains: []Train{{ID: "DART1"}}}}}}
	reports.forecast(&live, n)
	if len(live.RecentClosures) != 0 {
		t.Fatal("future estimate offered")
	}
	after := Snapshot{Mode: "live", Fetched: n + 85}
	reports.forecast(&after, n+85)
	e := after.RecentClosures["serpentine"]
	if len(e.ID) != 32 || e.End != n+80 {
		t.Fatalf("missing recent estimate: %+v", e)
	}
	clock := int64(n + 85)
	s := &Store{reports: reports, clock: func() int64 { return clock }}
	h := s.handler()
	req := func(json string) int {
		r := httptest.NewRequest("POST", "/api/closure-report", strings.NewReader(json))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	invalid := fmt.Sprintf(`{"id":%q,"closed":%d,"opened":%d}`, e.ID, n+120, n+130)
	if c := req(invalid); c != 400 {
		t.Fatalf("future: %d", c)
	}
	valid := fmt.Sprintf(`{"id":%q,"closed":%d,"opened":%d}`, e.ID, n, n+60)
	if c := req(valid); c != 200 {
		t.Fatalf("write: %d", c)
	}
	if c := req(valid); c != 200 {
		t.Fatalf("retry: %d", c)
	}
	read := func(url, auth string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", url, nil)
		if auth != "" {
			r.Header.Set("Authorization", "CrossingReport "+auth)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	url := "/api/debug?view=closure-reports"
	grant := func(n int64) string {
		stamp := strconv.FormatInt(n, 10)
		return stamp + "." + base64.RawURLEncoding.EncodeToString(ed25519.Sign(key, reportDebugMessage(stamp)))
	}
	token := grant(clock)
	if w := read(url, grant(clock-31)); w.Code != 401 {
		t.Fatalf("expired signature: %d", w.Code)
	}
	if w := read(url, ""); w.Code != 401 {
		t.Fatalf("public reports: %d", w.Code)
	}
	if w := read(url, "wrong"); w.Code != 401 {
		t.Fatalf("invalid token: %d", w.Code)
	}
	if w := read("/api/debug?view=bundle", token); strings.Contains(w.Body.String(), `"closed"`) {
		t.Fatal("public bundle contains reports")
	}
	if w := read(url, token); w.Code != 200 || strings.Count(w.Body.String(), `"crossing":"serpentine"`) != 1 || w.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("protected read: %d %s", w.Code, w.Body)
	}
	after = Snapshot{Mode: "live", Fetched: n + 200}
	reports.forecast(&after, n+200)
	if after.RecentClosures["serpentine"].ID != "" {
		t.Fatal("card persists 120 seconds after estimate")
	}
	clock += reportMaxAge
	if w := read(url, grant(clock)); !strings.Contains(w.Body.String(), `"reports":[]`) {
		t.Fatal("reports do not age out")
	}
}
func TestReportOverlapsAndNoPublicDebug(t *testing.T) {
	r := newClosureReports("")
	s := Snapshot{Mode: "live", Fetched: 1000, Windows: map[string][]Window{"lansdowne": {{Start: 999, End: 1060, Trains: []Train{{ID: "one"}}}, {Start: 1030, End: 1100, Trains: []Train{{ID: "two"}}}}}}
	r.forecast(&s, 1110)
	if len(s.RecentClosures) != 0 {
		t.Fatal("offered ambiguous estimates")
	}
	h := (&Store{reports: r}).handler()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api/debug?view=closure-reports", nil))
	if w.Code != 404 {
		t.Fatalf("debug without token: %d", w.Code)
	}
	test := httptest.NewRequest("POST", "/api/closure-report", strings.NewReader("{}"))
	test.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, test)
	if w.Code != 400 {
		t.Fatalf("submissions do not require debug token: %d", w.Code)
	}
}
