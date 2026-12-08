package main

import (
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestClosureReportsWriteOnlyAndDurable(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	reports := openClosureReports(dir)
	if reports == nil {
		t.Fatal("private reports disabled")
	}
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
	s := &Store{reports: reports, clock: func() int64 { return n + 85 }}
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
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("files %v %v", entries, err)
	}
	info, err := entries[0].Info()
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("file permission %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, entries[0].Name()))
	if err != nil || strings.Count(string(data), "\n") != 1 || !strings.Contains(string(data), `"crossing":"serpentine"`) {
		t.Fatalf("data: %q %v", data, err)
	}
	get := httptest.NewRecorder()
	h.ServeHTTP(get, httptest.NewRequest("GET", "/api/closure-report", nil))
	if get.Code != 405 {
		t.Fatalf("reports publicly readable: %d", get.Code)
	}
	after = Snapshot{Mode: "live", Fetched: n + 200}
	reports.forecast(&after, n+200)
	if after.RecentClosures["serpentine"].ID != "" {
		t.Fatal("card persists 120 seconds after estimate")
	}
}
func TestReportOverlapsAndDisabledStorage(t *testing.T) {
	dir := t.TempDir()
	os.Chmod(dir, 0700)
	r := openClosureReports(dir)
	s := Snapshot{Mode: "live", Fetched: 1000, Windows: map[string][]Window{"lansdowne": {{Start: 999, End: 1060, Trains: []Train{{ID: "one"}}}, {Start: 1030, End: 1100, Trains: []Train{{ID: "two"}}}}}}
	r.forecast(&s, 1110)
	if len(s.RecentClosures) != 0 {
		t.Fatal("offered ambiguous estimates")
	}
	w := httptest.NewRecorder()
	(&Store{}).handler().ServeHTTP(w, httptest.NewRequest("POST", "/api/closure-report", nil))
	if w.Code != 503 {
		t.Fatalf("missing store: %d", w.Code)
	}
}
