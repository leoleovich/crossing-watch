package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestReplayHTTPAllCrossings(t *testing.T) {
	b, q := loadReplay(t)
	n := b.Forecast.Fetched
	ps, stats := q.predictions(n)
	good := []string{}
	for k := range stations {
		good = append(good, k)
	}
	snap := Snapshot{Fetched: n, Mode: feedMode(len(good), stats), Boards: good, Crossings: crossings, Windows: map[string][]Window{}, Stats: stats, Version: version, CrossingConflicts: q.CrossingConflicts}
	for _, c := range crossings {
		snap.Windows[c.ID] = disruptions(c, ps[c.ID], n)
		if len(snap.Windows[c.ID]) == 0 {
			t.Fatalf("replay did not exercise %s", c.ID)
		}
	}
	snap.Reasons = qualityReasons(snap)
	s := &Store{clock: func() int64 { return n }, tracker: q, snap: snap, diag: diagnostic(snap, q, b.Diagnostics.Boards, b.Diagnostics.Current, time.Now(), 1)}
	srv := httptest.NewServer(s.handler())
	defer srv.Close()
	for _, path := range []string{"/", "/sw.js", "/api/forecast", "/api/metrics", "/api/debug", "/api/debug?view=bundle", "/api/debug?view=trains"} {
		r, e := http.Get(srv.URL + path)
		if e != nil {
			t.Fatal(path, e)
		}
		if r.StatusCode != 200 {
			r.Body.Close()
			t.Fatal(path, r.StatusCode)
		}
		if len(path) >= 5 && path[:5] == "/api/" {
			if r.Header.Get("Cache-Control") != "no-store" {
				t.Fatal(path, r.Header)
			}
			var v map[string]any
			if e := json.NewDecoder(r.Body).Decode(&v); e != nil {
				t.Fatal(path, e)
			}
		}
		r.Body.Close()
	}
	for _, c := range crossings {
		r, e := http.Get(srv.URL + "/api/debug?view=forecast&crossing=" + c.ID)
		if e != nil {
			t.Fatal(e)
		}
		var v struct {
			Version string   `json:"version"`
			Windows []Window `json:"windows"`
		}
		e = json.NewDecoder(r.Body).Decode(&v)
		r.Body.Close()
		if e != nil || v.Version != version || len(v.Windows) != len(snap.Windows[c.ID]) {
			t.Fatal(c.ID, v, e)
		}
	}
}
