package main

import (
	"fmt"
	"testing"
	"time"
)

func TestScreenshotElevenTrains(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 26, 0, 0, dublin).Unix()
	// Screenshot minutes, deliberately supplied out of order.
	mins := []int{32, 38, 37, 40, 41, 44, 46, 46, 51, 52, 55}
	dirs := []string{"N", "N", "N", "S", "N", "S", "N", "S", "S", "S", "N"}
	ts := []Train{}
	for i, m := range mins {
		ts = append(ts, Train{ID: fmt.Sprint(i), Kind: "DART", Direction: dirs[i], ETA: now + int64(m-26)*60, Uncertainty: 150})
	}
	ws := disruptions(crossings[1], ts, now)
	count := 0
	for i, w := range ws {
		count += len(w.Trains)
		if len(w.Trains) > 2 || w.End-w.Start > 2*(crossings[1].Lead+releaseEstimate) || w.RiskStart > w.Start || w.RiskEnd < w.End {
			t.Fatal(w)
		}
		if i > 0 && w.Start < ws[i-1].Start {
			t.Fatal("unsorted")
		}
	}
	if count != 11 || len(ws) < 6 {
		t.Fatalf("lost trains or merged cycles: %+v", ws)
	}
	t.Logf("11 trains retained across %d estimated cycles", len(ws))
}
func TestUncertaintyDoesNotJoinCycles(t *testing.T) {
	c := crossings[0]
	w := disruptions(c, []Train{{ID: "1", Direction: "N", ETA: 1100, Uncertainty: 150}, {ID: "2", Direction: "S", ETA: 1400, Uncertainty: 150}, {ID: "3", Direction: "N", ETA: 1700, Uncertainty: 150}}, 1000)
	if len(w) != 3 || w[0].RiskEnd < w[1].RiskStart {
		t.Fatal(w)
	}
}
func TestOpposingPairsEvenWithExpress(t *testing.T) {
	c := crossings[0]
	ts := []Train{{ID: "1", Direction: "N", Kind: "DART", ETA: 1100}, {ID: "2", Direction: "S", Kind: "DART", ETA: 1180}, {ID: "3", Direction: "S", Kind: "InterCity", ETA: 1260}, {ID: "4", Direction: "N", Kind: "DART", ETA: 1294}}
	w := disruptions(c, ts, 1000)
	if len(w) != 3 || len(w[0].Trains) != 1 || len(w[1].Trains) != 1 || len(w[2].Trains) != 2 || w[2].Trains[0].ID != "3" {
		t.Fatal(w)
	}
}
func TestSameDirectionAndDedup(t *testing.T) {
	a := Train{ID: "1", Direction: "N", ETA: 1100, Uncertainty: 60}
	b := Train{ID: "2", Direction: "N", ETA: 1150, Uncertainty: 60}
	w := disruptions(crossings[0], []Train{a, b, a}, 1000)
	if len(w) != 2 || len(w[0].Trains) != 1 || len(w[1].Trains) != 1 {
		t.Fatal(w)
	}
}
func TestExpiredNominalStillUncertain(t *testing.T) {
	w := disruptions(crossings[0], []Train{{ID: "1", Direction: "N", ETA: 950, Uncertainty: 60}}, 1000)
	if len(w) != 1 || w[0].End >= 1000 || w[0].RiskEnd <= 1000 {
		t.Fatal(w)
	}
}

func TestReopeningGapFitsWithoutMovingTrains(t *testing.T) {
	c := crossings[0]
	for _, tc := range []struct{ eta, end, start, gap int64 }{
		{1150, 1145, 1015, 0},  // Below the operational minimum.
		{1153, 1145, 1018, 0},  // One second short.
		{1154, 1108, 1128, 20}, // Exact operational minimum for same direction.
		{1159, 1113, 1133, 20}, // Under a minute is possible in the same direction.
		{1170, 1124, 1144, 20}, // Release moves earlier to leave enough time to lower.
		{1400, 1145, 1265, 0},  // Retain a naturally longer interval.
		{1120, 1145, 985, 0},   // Passage estimates too close.
	} {
		w := disruptions(c, []Train{{ID: "a", Direction: "N", ETA: 1100}, {ID: "b", Direction: "N", ETA: tc.eta}}, 1000)
		if len(w) != 2 || w[0].End != tc.end || w[1].Start != tc.start || w[1].EstimatedBreakBefore != tc.gap ||
			w[0].Trains[0].ETA != 1100 || w[1].Trains[0].ETA != tc.eta || w[0].RiskEnd != 1145 || w[1].RiskStart != tc.eta-c.Lead {
			t.Fatalf("second ETA %d: %+v", tc.eta, w)
		}
	}
}

func TestUnresolvedAdjacentCyclesDoNotCoverEarlierBreak(t *testing.T) {
	c := crossings[0]
	w := disruptions(c, []Train{{ID: "a", Direction: "N", ETA: 1100}, {ID: "b", Direction: "N", ETA: 1170}, {ID: "c", Direction: "N", ETA: 1175}}, 1000)
	if len(w) != 3 || w[1].Start-w[0].End != 20 || w[2].Start < w[1].Start || w[2].EstimatedBreakBefore != 0 {
		t.Fatal(w)
	}
}

func TestNonstopExpressThenFollowingDART(t *testing.T) {
	preceding := Train{ID: "1", ETA: 1066, Direction: "N", Kind: "DART"}
	express := Train{ID: "2", ETA: 1100, Direction: "S", Kind: "Train", PassThrough: true}
	dart := Train{ID: "3", ETA: 1150, Direction: "S", Kind: "DART"}
	extra := Train{ID: "4", ETA: 1160, Direction: "N", Kind: "DART"}
	c := crossings[0]
	w := disruptions(c, []Train{dart, express}, 1000)
	if len(w) != 1 || w[0].NominalCount != 2 {
		t.Fatal(w)
	}
	w = disruptions(c, []Train{dart, express, preceding, extra}, 1000)
	if len(w) != 2 || w[0].NominalCount != 3 || w[1].NominalCount != 1 || w[1].EstimatedBreakBefore != 0 {
		t.Fatal(w)
	}
	w = disruptions(c, []Train{dart, express, extra}, 1000)
	if len(w) != 1 || w[0].NominalCount != 3 {
		t.Fatal(w)
	}
	dart.ETA = 1190 // only 19 seconds open after normal release and before lowering
	w = disruptions(c, []Train{dart, express}, 1000)
	if len(w) != 1 || w[0].NominalCount != 2 {
		t.Fatal(w)
	}
	dart.ETA = 1191 // first spacing where the standard release supports a full 20-second gap
	w = disruptions(c, []Train{dart, express}, 1000)
	if len(w) != 2 || w[1].EstimatedBreakBefore != 20 || w[0].End != express.ETA+releaseEstimate {
		t.Fatal(w)
	}
	dart.ETA = 1150
	extra.ETA = 1185 // opposite from the DART, must split despite existing exception
	w = disruptions(c, []Train{dart, express, extra}, 1000)
	if len(w) != 2 || w[0].NominalCount != 2 || w[1].EstimatedBreakBefore != 20 {
		t.Fatal(w)
	}
	express.PassThrough = false // public service name alone is not evidence
	dart.ETA = 1150
	w = disruptions(c, []Train{dart, express, preceding}, 1000)
	if len(w) != 2 || w[0].NominalCount != 2 || w[1].EstimatedBreakBefore != 0 {
		t.Fatal(w)
	}
}

func TestOpposingPairRemainsTogetherAt34ButFitsReopeningAt35(t *testing.T) {
	c := crossings[0]
	a := Train{ID: "a", ETA: 1100, Direction: "N"}
	b := Train{ID: "b", ETA: 1134, Direction: "S"}
	w := disruptions(c, []Train{a, b}, 1000)
	if len(w) != 1 || w[0].NominalCount != 2 {
		t.Fatal(w)
	}
	b.ETA = 1135
	w = disruptions(c, []Train{a, b}, 1000)
	if len(w) != 2 || w[1].EstimatedBreakBefore != 20 || w[0].End != 1105 || w[1].Start != 1125 ||
		w[0].Trains[0].ETA != a.ETA || w[1].Trains[0].ETA != b.ETA {
		t.Fatal(w)
	}
}

func TestActiveOpposingPairDoesNotInventBreakFromOneProvisionalShift(t *testing.T) {
	c := crossings[0]
	a := Train{ID: "a", ETA: 1100, Direction: "S"}
	b := Train{ID: "b", ETA: 1103, Direction: "N"}
	prev := disruptions(c, []Train{a, b}, 1090)
	b.ETA = 1163
	got := disruptionContinuity(c, []Train{a, b}, prev, []string{a.ID}, nil, 1095)
	if len(got) != 1 || got[0].NominalCount != 2 || got[0].End != 1208 || got[0].Trains[1].ETA != 1163 {
		t.Fatal(got)
	}
	split := disruptions(c, []Train{a, b}, 1095)
	if len(split) != 2 || split[1].EstimatedBreakBefore != 20 {
		t.Fatal(split)
	}
	for _, tc := range []struct {
		name      string
		eta, now  int64
		conflicts []string
	}{
		{"reliable times", 1163, 1095, nil},
		{"no active pair yet", 1163, 950, []string{a.ID}},
		{"longer spacing", 1176, 1095, []string{a.ID}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b.ETA = tc.eta
			if got := disruptionContinuity(c, []Train{a, b}, prev, tc.conflicts, nil, tc.now); len(got) != 2 || got[1].EstimatedBreakBefore != 20 {
				t.Fatal(got)
			}
		})
	}
}

func TestActivePairKeepsExistingETAWhenSecondWaitsAtAdjacentUpstreamPlatform(t *testing.T) {
	c := crossings[0] // Lansdowne's station is before the crossing northbound.
	a := Train{ID: "first", ETA: 1100, Direction: "S", Uncertainty: 150}
	b := Train{ID: "second", ETA: 1175, Direction: "N"}
	const n int64 = 1145
	prior := Window{Start: 965, End: 1220, Trains: []Train{a, b}, NominalCount: 2}
	q := NewTracker()
	x := tr(q, "TRAIN", "N", n, Stop{Code: "LDWNE", Order: 1, Arrival: n - 50})
	x.updateState(n)
	tracked := map[string]*TrackedTrain{b.ID: x}
	got := disruptionContinuity(c, []Train{a}, []Window{prior}, []string{b.ID}, tracked, n)
	if len(got) != 1 || got[0].NominalCount != 2 || got[0].Trains[1].ETA != 1175 {
		t.Fatal(got)
	}
	for _, at := range []int64{n + 30, n + 61} {
		got = disruptionContinuity(c, []Train{a}, []Window{prior}, []string{b.ID}, tracked, at)
		if (len(got) > 0 && got[0].NominalCount == 2) != (at <= b.ETA+30) {
			t.Fatal(at, got)
		}
	}
	x.Stops["LDWNE"] = Stop{Code: "LDWNE", Order: 1, Arrival: n - 50, Departure: n - 30}
	x.updateState(n)
	got = disruptionContinuity(c, []Train{a}, []Window{prior}, []string{b.ID}, tracked, n)
	if len(got) != 1 || got[0].NominalCount != 1 {
		t.Fatal(got)
	}
}

func TestTwoNominalGapsCannotSqueezeMiddleClosureIntoASliver(t *testing.T) {
	c := crossings[0]
	w := disruptions(c, []Train{
		{ID: "first", ETA: 1100, Direction: "S"},
		{ID: "middle", ETA: 1144, Direction: "N"},
		{ID: "last", ETA: 1188, Direction: "S"},
	}, 1000)
	if len(w) != 3 || w[1].EstimatedBreakBefore != 20 || w[2].EstimatedBreakBefore != 0 {
		t.Fatal(w)
	}
	for i, window := range w {
		want := int64(1100 + i*44)
		if window.End-window.Start < minimumStandalone || window.Trains[0].ETA != want {
			t.Fatalf("changed passage time or manufactured a sliver: %+v", window)
		}
	}
	if w[2].Start > w[1].End {
		t.Fatal("promised reopening between overlapping windows", w)
	}
}
