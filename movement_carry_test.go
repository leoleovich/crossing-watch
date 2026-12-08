package main

import "testing"

func carryTrack(n int64) (*Tracker, *TrackedTrain) {
	x := &TrackedTrain{ID: "one", Code: "E001", Direction: "S", Kind: "DART", State: "stale", PositionKnown: true, Position: stations["LDWNE"], LastLocation: "LDWNE", LastEvent: n - 10, LastSeen: n - 10, Stops: map[string]Stop{"LDWNE": {Code: "LDWNE", Departure: n - 10}, "SMONT": {Code: "SMONT"}}}
	return &Tracker{Trains: map[string]*TrackedTrain{x.ID: x}, CrossingConflicts: map[string][]string{"serpentine": {x.ID}}, LastPlans: map[string][]ForecastStop{}, Runs: map[string]*sampleSet{}}, x
}
func TestCarryShortGapKeepsSameTrainAndETAButDoesNotResetAge(t *testing.T) {
	const n int64 = 10000
	s := new(Store)
	tr, x := carryTrack(n)
	y := carriedTrain(x, n+240)
	y.Basis = "Station forecast"
	p := map[string][]Train{"serpentine": {y}}
	if s.carryProjections(p, tr, n, true) != 0 || len(p["serpentine"]) != 1 {
		t.Fatal(p)
	}
	for _, at := range []int64{n + 45, n + 100} {
		x.LastSeen = at - 5
		p = map[string][]Train{}
		if s.carryProjections(p, tr, at, true) != 1 || len(p["serpentine"]) != 1 || p["serpentine"][0].ETA != n+240 || p["serpentine"][0].Basis != movementCarryBasis {
			t.Fatal(at, p)
		}
		if len(disruptions(crossings[1], p["serpentine"], at)) != 1 {
			t.Fatal("projection should become a regular estimate")
		}
	}
	x.LastSeen = n + 150
	p = map[string][]Train{}
	if s.carryProjections(p, tr, n+151, true) != 0 || len(p["serpentine"]) != 0 {
		t.Fatal("age reset despite no new evidence", p)
	}
}
func TestCarryUsesActualDepartureAndLearnedRunWhenNextUpdateMissing(t *testing.T) {
	const n int64 = 10000
	s := new(Store)
	tr, x := carryTrack(n)
	tr.LastPlans[x.ID] = []ForecastStop{{Code: "LDWNE", D: n - 10, ActualD: true}, {Code: "SMONT", A: n + 200, BaseA: n + 200}}
	tr.Runs["LDWNE/SMONT"] = &sampleSet{Values: []int64{66, 72, 78}}
	p := map[string][]Train{}
	if s.carryProjections(p, tr, n, true) != 1 || len(p["serpentine"]) != 1 || p["serpentine"][0].ETA != n+30 {
		t.Fatal("expected the travel-time projection, not the scheduled-only arrival", p)
	}
}
func TestCarryDoesNotInventDepartureOrRecreatePassedTrain(t *testing.T) {
	const n int64 = 10000
	s := new(Store)
	tr, x := carryTrack(n)
	p := map[string][]Train{"serpentine": {carriedTrain(x, n+120)}}
	s.carryProjections(p, tr, n, true)
	x.State = "departure overdue"
	p = map[string][]Train{}
	if s.carryProjections(p, tr, n+45, true) != 0 {
		t.Fatal("assumed departure from a held train", p)
	}
	x.State = "stale"
	x.Position = stations["SMONT"]
	x.LastLocation = "SMONT"
	p = map[string][]Train{"serpentine": {carriedTrain(x, n+250)}}
	s.carryProjections(p, tr, n+60, true)
	p = map[string][]Train{}
	if s.carryProjections(p, tr, n+75, true) != 0 {
		t.Fatal("rerendered passed train", p)
	}
}
