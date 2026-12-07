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
func TestOpposingPairAndExpressTriple(t *testing.T) {
	c := crossings[0]
	ts := []Train{{ID: "1", Direction: "N", Kind: "DART", ETA: 1100}, {ID: "2", Direction: "S", Kind: "DART", ETA: 1180}, {ID: "3", Direction: "S", Kind: "InterCity", ETA: 1260}, {ID: "4", Direction: "N", Kind: "DART", ETA: 1300}}
	w := disruptions(c, ts, 1000)
	if len(w) != 2 || len(w[0].Trains) != 3 || len(w[1].Trains) != 1 {
		t.Fatal(w)
	}
	ts[2].Kind = "Train"
	w = disruptions(c, ts, 1000)
	if len(w) != 2 || len(w[0].Trains) != 2 || len(w[1].Trains) != 2 {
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
