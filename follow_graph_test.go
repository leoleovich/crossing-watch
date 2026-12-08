package main

import (
	"fmt"
	"testing"
)

func graphPlan(id, dir, station string, now int64, stops ...ForecastStop) *Plan {
	return &Plan{
		X:          &TrackedTrain{ID: id, Direction: dir, Kind: "DART", State: "departed", PositionKnown: true, Position: stations[station], LastLocation: station, LastEvent: now - 30},
		OrderKnown: true, Stops: stops,
	}
}
func TestFollowGraphPropagatesThroughMultipleTrainsAndStops(t *testing.T) {
	const n int64 = 10000
	s := func(code string, a, d int64) ForecastStop { return ForecastStop{Code: code, A: n + a, D: n + d} }
	a := graphPlan("a", "S", "GCDK", n, s("GCDK", -50, -30), s("LDWNE", 120, 150), s("SMONT", 230, 245))
	b := graphPlan("b", "S", "PERSE", n, s("GCDK", 20, 40), s("LDWNE", 90, 115), s("SMONT", 175, 200))
	c := graphPlan("c", "S", "TARA", n, s("GCDK", 45, 65), s("LDWNE", 105, 125), s("SMONT", 195, 205))
	q := NewTracker()
	q.FollowClearance = clearanceHistory{}
	for i, gap := range []int64{18, 22, 25, 100} {
		q.FollowClearance[clearancePair{"S", "LDWNE", fmt.Sprint(i), fmt.Sprint(i + 1)}] = clearanceSample{n - 300, gap}
	}
	count := q.followGraph([]*Plan{c, b, a}, n)
	if count != 2 || b.X.Ahead != "a" || c.X.Ahead != "b" {
		t.Fatalf("dependency did not cascade: count=%d, %s -> %s", count, b.X.Ahead, c.X.Ahead)
	}
	if fs(b, "LDWNE").A != n+168 || fs(c, "LDWNE").A != n+211 ||
		fs(c, "SMONT").A < fs(b, "SMONT").A || fs(b, "LDWNE").D-fs(b, "LDWNE").A != 25 {
		t.Fatalf("clearance, original dwell, or ordering not respected: b=%+v c=%+v", b.Stops, c.Stops)
	}
}
func TestFollowGraphDoesNotInventDirectionOrTrackOrder(t *testing.T) {
	const n int64 = 10000
	s := func(code string, a, d int64) ForecastStop { return ForecastStop{Code: code, A: n + a, D: n + d} }
	q := NewTracker()
	a := graphPlan("a", "S", "GCDK", n, s("GCDK", 10, 70), s("LDWNE", 120, 170), s("SMONT", 240, 260))
	b := graphPlan("b", "N", "SMONT", n, s("SMONT", 30, 60), s("LDWNE", 70, 80), s("GCDK", 100, 110))
	other := graphPlan("branch", "S", "PERSE", n, s("PERSE", 30, 60), s("LDWNE", 70, 80), s("SIDNY", 120, 140))
	unknown := graphPlan("unknown", "S", "TARA", n, s("GCDK", 0, 10), s("LDWNE", 40, 60))
	unknown.OrderKnown = false
	if q.followGraph([]*Plan{a, b, other, unknown}, n) != 0 {
		t.Fatal(b, other, unknown)
	}
}
func TestFollowGraphMarksHoldWithoutFabricatingRelease(t *testing.T) {
	const n int64 = 10000
	s := func(code string, a, d int64) ForecastStop { return ForecastStop{Code: code, A: n + a, D: n + d} }
	q := NewTracker()
	a := graphPlan("a", "S", "LDWNE", n, s("GCDK", -180, -170), s("LDWNE", -90, -40), s("SMONT", 40, 60))
	a.Unresolved = true
	a.X.State = "departure overdue"
	b := graphPlan("b", "S", "GCDK", n, s("GCDK", 15, 30), s("LDWNE", 80, 95), s("SMONT", 140, 180))
	c := graphPlan("c", "S", "PERSE", n, s("GCDK", 45, 65), s("LDWNE", 105, 125), s("SMONT", 195, 205))
	d := graphPlan("well-back", "S", "TARA", n, s("GCDK", 290, 320), s("LDWNE", 415, 455), s("SMONT", 500, 530))
	if count := q.followGraph([]*Plan{c, a, d, b}, n); count != 2 || b.QueueBlockedAt != "LDWNE" ||
		c.QueueBlockedAt != "LDWNE" || c.X.Ahead != "b" || d.QueueBlockedAt != "" || fs(b, "LDWNE").D != n+95 {
		t.Fatalf("incorrect unresolved route dependency: count=%d %+v %+v %+v", count, b, c, d)
	}
}

func TestCrossingOrderCarryRespectsDirectionAndNextCrossing(t *testing.T) {
	const n int64 = 10000
	q := NewTracker()
	q.CrossingOrder = map[string]crossingProgress{
		"lead": {"S", .8}, "follow": {"S", 0}, "north": {"N", -3.0}, "unknown": {},
	}
	raw := map[string][]Train{
		"lansdowne":  {{ID: "follow", Direction: "S", ETA: n + 220}, {ID: "lead", Direction: "S", ETA: n + 260}, {ID: "north", Direction: "N", ETA: n + 150}},
		"serpentine": {{ID: "lead", Direction: "S", ETA: n + 300}, {ID: "follow", Direction: "S", ETA: n + 285}, {ID: "unknown", Direction: "S", ETA: n + 255}},
	}
	if count := q.constrainCrossingOrder(raw, n); count != 2 || raw["lansdowne"][0].ETA != n+260 ||
		raw["serpentine"][1].ETA != n+325 || raw["serpentine"][2].ETA != n+255 ||
		raw["lansdowne"][2].ETA != n+150 {
		t.Fatal(raw)
	}
}

func TestCrossingOrderIncludesObservedExpressButNotUnverifiedJunctionTraffic(t *testing.T) {
	const n int64 = 10000
	q := NewTracker()
	route := []ForecastStop{{Code: "GCDK"}, {Code: "SMONT"}}
	express := graphPlan("express", "S", "GCDK", n, route...)
	express.X.Kind = "Train"
	junction := graphPlan("junction", "S", "TARA", n, route...)
	unverified := graphPlan("unverified", "S", "PERSE", n, route...)
	unverified.OrderKnown = false
	q.projectOrder([]*Plan{express, junction, unverified}, n)
	if len(q.CrossingOrder) != 1 || q.CrossingOrder["express"].direction != "S" {
		t.Fatal(q.CrossingOrder)
	}
}
