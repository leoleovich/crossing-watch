package main

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestClosureReportsInMemoryAndExistingBundle(t *testing.T) {
	reports := newClosureReports()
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
	read := func(url string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", url, nil))
		return w
	}
	url := "/api/debug?view=bundle"
	w := read(url)
	var doc struct {
		Reports []map[string]any `json:"closureReports"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &doc) != nil || len(doc.Reports) != 1 {
		t.Fatalf("missing report in bundle: %d %s", w.Code, w.Body)
	}
	entry := doc.Reports[0]
	if len(entry) != 6 || entry["crossing"] != "serpentine" || entry["closed"] != float64(n) || entry["opened"] != float64(n+60) {
		t.Fatalf("unexpected report fields: %v", entry)
	}
	for _, field := range []string{"id", "ip", "received", "token", "device"} {
		if _, ok := entry[field]; ok {
			t.Fatalf("extra field exposed: %s", field)
		}
	}
	if strings.Contains(w.Body.String(), e.ID) || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("bundle leaked the submission token or is cacheable")
	}
	if w := read("/api/forecast"); strings.Contains(w.Body.String(), `"closureReports"`) {
		t.Fatal("report affected forecast payload")
	}
	after = Snapshot{Mode: "live", Fetched: n + 200}
	reports.forecast(&after, n+200)
	if after.RecentClosures["serpentine"].ID != "" {
		t.Fatal("card persists 120 seconds after estimate")
	}
	clock += reportMaxAge
	w = read(url)
	if json.Unmarshal(w.Body.Bytes(), &doc) != nil || doc.Reports == nil || len(doc.Reports) != 0 {
		t.Fatal("empty report list should persist after age-out")
	}

}
func TestReportOverlapsAndNoSeparateDebug(t *testing.T) {
	r := newClosureReports()
	s := Snapshot{Mode: "live", Fetched: 1000, Windows: map[string][]Window{"lansdowne": {{Start: 999, End: 1060, Trains: []Train{{ID: "one"}}}, {Start: 1030, End: 1100, Trains: []Train{{ID: "two"}}}}}}
	r.forecast(&s, 1110)
	if len(s.RecentClosures) != 0 {
		t.Fatal("offered ambiguous estimates")
	}
	h := (&Store{reports: r}).handler()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api/debug?view=closure-reports", nil))
	if w.Code != 400 {
		t.Fatalf("unexpected separate debug view: %d", w.Code)
	}
	test := httptest.NewRequest("POST", "/api/closure-report", strings.NewReader("{}"))
	test.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, test)
	if w.Code != 400 {
		t.Fatalf("submissions do not require debug token: %d", w.Code)
	}
}
