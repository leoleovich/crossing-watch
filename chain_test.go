package main

import (
	"strings"
	"testing"
)

// A train standing at a platform for less than its learned recorded dwell (+lag)
// is not held: its departure is estimated instead of dropping it as unresolved.
func TestLearnedDwellResolvesNormalStop(t *testing.T) {
	const n int64 = 10000
	q := NewTracker()
	for _, v := range []int64{66, 70, 72, 74, 78} {
		addSample(q.Dwells, "S/LDWNE", v)
	}
	for _, v := range []int64{34, 36, 38} {
		addSample(q.Runs, "LDWNE/SMONT", v)
	}
	// Arrived 60 s ago; the published departure is the arrival minute (0 s dwell, already past).
	x := tr(q, "A", "S", n, Stop{Code: "LDWNE", Order: 1, Kind: "S", Arrival: n - 60, ExpectedA: n - 60, ExpectedD: n - 60},
		Stop{Code: "SMONT", Order: 2, Kind: "S", ExpectedA: n, ExpectedD: n})
	pred, _ := q.predictions(n)
	if x.State != "at station" {
		t.Fatalf("normal dwell flagged %q", x.State)
	}
	got := pred["serpentine"]
	// departure = arrival + median 72 = n+12; SMONT = n+12+36; Serpentine at 0.558 of the leg = n+32
	if len(got) != 1 || got[0].ETA != n+32 || !strings.Contains(got[0].Basis, "Learned run/dwell") {
		t.Fatalf("got %+v conflicts %v", got, q.CrossingConflicts)
	}
	if s := fs(&Plan{Stops: q.LastPlans[x.ID]}, "LDWNE"); s.D != n+12 {
		t.Fatalf("learned departure %+v", s)
	}
}

// Beyond the learned p90 dwell plus reporting lag the train is treated as held,
// exactly as before: no invented departure.
func TestLongDwellStillTreatedAsHold(t *testing.T) {
	const n int64 = 10000
	q := NewTracker()
	for _, v := range []int64{66, 70, 72, 74, 78} {
		addSample(q.Dwells, "S/LDWNE", v)
	}
	y := tr(q, "B", "S", n, Stop{Code: "LDWNE", Order: 1, Kind: "S", Arrival: n - 400, ExpectedA: n - 400, ExpectedD: n - 400},
		Stop{Code: "SMONT", Order: 2, Kind: "S", ExpectedA: n - 340, ExpectedD: n - 340})
	pred, _ := q.predictions(n)
	if y.State != "departure overdue" || len(pred["serpentine"]) != 0 {
		t.Fatalf("state %q forecast %+v", y.State, pred["serpentine"])
	}
	found := false
	for _, id := range q.CrossingConflicts["serpentine"] {
		found = found || id == y.ID
	}
	if !found {
		t.Fatalf("held train not reported as unresolved: %v", q.CrossingConflicts)
	}
}

// Without learned samples the published plan is unchanged (cold start).
func TestChainColdStartKeepsPublishedPlan(t *testing.T) {
	const n int64 = 10000
	q := NewTracker()
	z := tr(q, "C", "S", n, Stop{Code: "LDWNE", Order: 1, Kind: "S", Departure: n - 5},
		Stop{Code: "SMONT", Order: 2, Kind: "S", ExpectedA: n + 100, ExpectedD: n + 130})
	q.predictions(n)
	if s := fs(&Plan{Stops: q.LastPlans[z.ID]}, "SMONT"); s.A != n+100 || s.D != n+130 {
		t.Fatalf("cold start changed the plan: %+v", s)
	}
}

func TestDwellSamplesSkipLayoversAndSeparateTimingPoints(t *testing.T) {
	const n int64 = 10000
	q := NewTracker()
	tr(q, "D", "S", n, Stop{Code: "PERSE", Order: 1, Kind: "O", Arrival: n - 900, Departure: n - 60},
		Stop{Code: "GCDK", Order: 2, Kind: "T", Arrival: n - 20, Departure: n - 2})
	if q.Dwells["S/PERSE"] != nil {
		t.Fatal("origin layover learned as a station dwell")
	}
	if s := q.Dwells["S/GCDK/T"]; s == nil || len(s.Values) != 1 || s.Values[0] != 18 || q.Dwells["S/GCDK"] != nil {
		t.Fatalf("timing point dwell keys: %+v %+v", q.Dwells["S/GCDK/T"], q.Dwells["S/GCDK"])
	}
}
