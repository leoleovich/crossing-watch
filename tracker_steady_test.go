package main

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
)

func TestOverdueReleaseDoesNotChasePollClock(t *testing.T) {
	const n int64 = 10000
	q := NewTracker()
	stops := []Stop{
		{Code: "LDWNE", Order: 1, Arrival: n - 180, ExpectedD: n - 120},
		{Code: "SMONT", Order: 2, ExpectedA: n - 30, ExpectedD: n + 10},
	}
	x := tr(q, "A", "S", n, stops...)
	for i := int64(0); i < 6; i++ {
		now := n + i*30
		// Poll freshness alone isn't new movement or new expectation.
		x.LastSeen = now
		q.ingestDetail(x, stops, now)
		pred, _ := q.predictions(now)
		if len(pred["serpentine"]) != 0 || !hasID(q.CrossingConflicts["serpentine"], x.ID) {
			t.Fatalf("poll %d created an unsupported release: %v %v", i, pred, q.CrossingConflicts)
		}
	}
}

func TestForecastAPIUsesSupportedReleaseAndExpiresWithoutSliding(t *testing.T) {
	const n int64 = 10000
	q := NewTracker()
	stops := []Stop{
		{Code: "LDWNE", Order: 1, Arrival: n - 180, ExpectedD: n - 120},
		{Code: "SMONT", Order: 2, ExpectedA: n + 200, ExpectedD: n + 240},
	}
	x := tr(q, "A", "S", n, stops...)
	for _, v := range []int64{85, 90, 95} {
		addSample(q.Runs, "LDWNE/SMONT", v)
	}
	for i, sec := range []int64{0, 30, 60, 110, 111, 130, 150} {
		now := n + sec
		x.LastSeen = now
		q.ingestDetail(x, stops, now)
		if i == 6 { // Actual departure and revised arrival recover timing.
			q.ingestDetail(x, []Stop{
				{Code: "LDWNE", Order: 1, Arrival: n - 180, Departure: now - 5},
				{Code: "SMONT", Order: 2, ExpectedA: now + 130},
			}, now)
		}
		pred, _ := q.predictions(now)
		s := &Store{clock: func() int64 { return now }, snap: Snapshot{Fetched: now, Windows: map[string][]Window{}, CrossingConflicts: q.CrossingConflicts}, tracker: q}
		for _, c := range crossings {
			s.snap.Windows[c.ID] = disruptions(c, pred[c.ID], now)
		}
		w := httptest.NewRecorder()
		s.handler().ServeHTTP(w, httptest.NewRequest("GET", "/api/forecast", nil))
		var snap Snapshot
		if err := json.Unmarshal(w.Body.Bytes(), &snap); w.Code != 200 || err != nil {
			t.Fatalf("forecast response %d: %v", w.Code, err)
		}
		ww := snap.Windows["serpentine"]
		switch {
		case i <= 3:
			if len(ww) != 1 || len(ww[0].Trains) != 1 || ww[0].Trains[0].ETA != n+160 || hasID(snap.CrossingConflicts["serpentine"], x.ID) {
				t.Fatalf("stable forecast at poll %d: %v %v", i, ww, snap.CrossingConflicts)
			}
		case i <= 5:
			if len(ww) != 0 || !hasID(snap.CrossingConflicts["serpentine"], x.ID) {
				t.Fatalf("expired release at poll %d: %v %v", i, ww, snap.CrossingConflicts)
			}
		default:
			if len(ww) != 1 || len(ww[0].Trains) != 1 || ww[0].Trains[0].ETA != now+45 || hasID(snap.CrossingConflicts["serpentine"], x.ID) {
				t.Fatalf("observed departure did not recover: %v %v", ww, snap.CrossingConflicts)
			}
		}
	}
}

func TestUnresolvedHoldPreservesOnlyDownstreamProvisionalBoardBracket(t *testing.T) {
	const n int64 = 10000
	q := NewTracker()
	x := tr(q, "A", "N", n,
		Stop{Code: "SIDNY", Order: 1, Arrival: n - 180, ExpectedD: n - 60},
		Stop{Code: "SMONT", Order: 2},
		Stop{Code: "LDWNE", Order: 3},
	)
	x.Board["SIDNY"] = Row{D: n - 60}
	x.Board["SMONT"] = Row{A: n + 40, D: n + 60}
	x.Board["LDWNE"] = Row{A: n + 180}
	for _, sec := range []int64{0, 30, 120, 121} {
		now := n + sec
		for k := range x.Board {
			x.BoardSeen[k] = now
		}
		x.LastSeen = now
		pred, _ := q.predictions(now)
		if len(pred["sydney"]) != 0 || !hasID(q.CrossingConflicts["sydney"], x.ID) {
			t.Fatalf("supported hold segment appeared clear or received guessed ETA: %v %v", pred, q.CrossingConflicts)
		}
		got := pred["serpentine"]
		if !hasID(q.CrossingConflicts["serpentine"], x.ID) {
			t.Fatalf("downstream uncertainty lost at %d: %v", sec, q.CrossingConflicts)
		}
		if sec < 113 {
			if len(got) != 1 || got[0].ETA != n+113 || got[0].Basis != "Departure unobserved · provisional estimate from downstream boards" {
				t.Fatalf("wrong provisional estimate at %d: %v", sec, got)
			}
		} else if len(got) != 0 {
			t.Fatalf("expired provisional forecast slid to a later time: %v", got)
		}
	}
	if len(x.Pending) != 0 {
		t.Fatalf("provisional forecast entered confirmed-movement scoring: %v", x.Pending)
	}
}
