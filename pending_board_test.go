package main

import (
	"testing"
	"time"
)

func TestPendingClearsOnCorroboratedDownstreamBoards(t *testing.T) {
	n := int64(1735732800)
	q := NewTracker()
	x := tr(q, "TEST", "N", n,
		Stop{Code: "SMONT", Order: 2, Arrival: n - 160, Departure: n - 90},
		Stop{Code: "LDWNE", Order: 3, ExpectedA: n - 25, ExpectedD: n + 15})
	x.LastCurrent, x.CurrentStatus = n, "R"
	set := func(k, loc string, offset int64) {
		x.Board[k] = Row{LastLocation: loc, ServerTime: time.Unix(n+offset, 0).UTC().Format(time.RFC3339), A: n + 10, D: n + 15}
		x.BoardSeen[k] = n
	}
	set("SMONT", "Arrived Sandymount", -105)
	set("LDWNE", "Arrived Lansdowne Road", -20)
	check := func(want bool) {
		t.Helper()
		p, _ := q.predictions(n)
		if got := hasID(q.CrossingConflicts["serpentine"], x.ID); got != want {
			t.Fatalf("pending = %v, want %v; forecast: %+v", got, want, p["serpentine"])
		}
		if !want && len(p["serpentine"]) != 0 {
			t.Fatalf("board reports should not create a passage estimate: %+v", p["serpentine"])
		}
	}
	check(true) // One fresh board is not enough.
	set("GCDK", "Arrived Lansdowne Road", -21)
	check(false) // Two fresh boards agree and the Sandymount board is older.
	set("PERSE", "Arrived Sandymount", -18)
	check(true) // A conflicting contemporaneous report still counts.
	delete(x.Board, "PERSE")
	set("LDWNE", "Arrived Lansdowne Road", -120)
	set("GCDK", "Arrived Lansdowne Road", -121)
	check(true) // Refetching reports older than the last observed movement is not enough.
}

func TestExtrapolateFromReportedDepartureAndNextStop(t *testing.T) {
	n := int64(1735732800)
	q := NewTracker()
	x := tr(q, "TEST", "S", n,
		Stop{Code: "LDWNE", Order: 2, Arrival: n - 100, ExpectedD: n - 40, ScheduledD: n - 80},
		Stop{Code: "SMONT", Order: 3, ExpectedA: n + 70, ScheduledA: n + 40})
	x.LastCurrent, x.CurrentStatus = n, "R"
	set := func(k, loc string, offset int64) {
		x.Board[k] = Row{LastLocation: loc, ServerTime: time.Unix(n+offset, 0).UTC().Format(time.RFC3339)}
		x.BoardSeen[k] = n
	}
	set("LDWNE", "Departed Lansdowne Road", -12)
	check := func(at int64, want bool) int64 {
		t.Helper()
		p, _ := q.predictions(at)
		for _, v := range p["serpentine"] {
			if v.Basis == "Departure reported by station boards · estimated passage" {
				if !want || v.Uncertainty != 150 || x.Stops["LDWNE"].Departure != 0 ||
					!hasID(q.CrossingConflicts["serpentine"], x.ID) {
					t.Fatalf("unexpected or overstated estimate: %+v", v)
				}
				return v.ETA
			}
		}
		if want {
			t.Fatalf("missing extrapolation: %+v %v", p["serpentine"], q.CrossingConflicts)
		}
		return 0
	}
	check(n, false)
	set("GCDK", "Departed Lansdowne Road", -13)
	first := check(n, true)
	if next := check(n+12, true); next != first {
		t.Fatalf("ETA slid forward without evidence: %d != %d", first, next)
	}
	set("PERSE", "Arrived Lansdowne Road", -11)
	check(n, false)
	delete(x.Board, "PERSE")
	check(first+1, false)
}
