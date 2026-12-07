package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestFeedStatusRetainsLastSuccess(t *testing.T) {
	f := FeedStatus{}.observe(100, 3, nil).observe(110, 0, errors.New("HTTP 429"))
	if f.OK || f.LastSuccess != 100 || f.LastAttempt != 110 || f.Rows != 3 || f.ConsecutiveFailures != 1 || f.Error != "HTTP 429" {
		t.Fatalf("%+v", f)
	}
	f = f.observe(120, 0, nil)
	if !f.OK || f.Rows != 0 || f.Error != "" || f.ConsecutiveFailures != 0 || f.LastSuccess != 120 {
		t.Fatalf("%+v", f)
	}
}
func TestDebugAPI(t *testing.T) {
	now := time.Now().Unix()
	tr := NewTracker()
	x := tr.get("E123", "07 Dec 2026", now)
	x.LastSeen = now
	x.State = "departure overdue"
	x.Board["LDWNE"] = Row{A: now, D: now + 60}
	x.BoardSeen["LDWNE"] = now
	tr.LastPlans = map[string][]ForecastStop{x.ID: {{Code: "LDWNE", A: now, D: now + 90}}}
	snap := Snapshot{Fetched: now, Mode: "partial", Crossings: crossings, Boards: []string{"LDWNE"}, Stats: TrackerStats{CurrentFeed: true, MovementNeeded: 2, MovementFresh: 1}, Windows: map[string][]Window{"serpentine": {}}}
	boards := map[string]FeedStatus{"LDWNE": FeedStatus{}.observe(now, 1, nil)}
	d := diagnostic(snap, tr, boards, FeedStatus{}.observe(now, 1, nil), time.Now(), 1)
	s := &Store{snap: snap, diag: d}
	// Prove the published diagnostics do not alias the tracker or health map.
	x.Board["LDWNE"] = Row{A: 1}
	tr.LastPlans[x.ID][0].A = 1
	delete(boards, "LDWNE")
	for _, tc := range []struct {
		path, method string
		code         int
		want         string
	}{
		{"/api/debug", "GET", 200, "movement_coverage_incomplete"},
		{"/api/debug?view=trains", "GET", 200, "E123"},
		{"/api/debug?view=bundle", "GET", 200, "expectedArrival"},
		{"/api/debug?view=train&train=E123%7C07%20Dec%202026", "GET", 200, "expectedArrival"},
		{"/api/debug?view=forecast&crossing=serpentine", "GET", 200, "serpentine"},
		{"/api/debug?view=forecast&crossing=bad", "GET", 400, "unknown crossing"},
		{"/api/debug?view=train&train=bad", "GET", 404, "not in current snapshot"},
		{"/api/debug", "POST", 405, "method not allowed"},
	} {
		w := httptest.NewRecorder()
		s.debugHandler(w, httptest.NewRequest(tc.method, tc.path, nil))
		if w.Code != tc.code || !strings.Contains(w.Body.String(), tc.want) || !json.Valid(w.Body.Bytes()) || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s: %d %s", tc.path, w.Code, w.Body.String())
		}
	}
	if d.Trains[0].Boards[0].ExpectedArrival != now || d.Trains[0].Plan[0].A != now || !d.Boards["LDWNE"].OK {
		t.Fatal("snapshot aliases mutable inputs")
	}
	s.diag.Fetched = now - 121
	w := httptest.NewRecorder()
	s.debugHandler(w, httptest.NewRequest(http.MethodGet, "/api/debug", nil))
	if !strings.Contains(w.Body.String(), "snapshot_stale") {
		t.Fatal(w.Body.String())
	}
	s = &Store{}
	w = httptest.NewRecorder()
	s.debugHandler(w, httptest.NewRequest(http.MethodGet, "/api/debug", nil))
	if !strings.Contains(w.Body.String(), "initializing") {
		t.Fatal(w.Body.String())
	}
}
