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
