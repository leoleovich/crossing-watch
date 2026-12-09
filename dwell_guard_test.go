package main

import "testing"

func TestPeerGuardKeepsUsablePublishedDwell(t *testing.T) {
	q := NewTracker()
	for _, v := range []int64{60, 66, 72, 78, 84} {
		addSample(q.Dwells, "S/LDWNE", v)
	}
	x := &TrackedTrain{Direction: "S", Stops: map[string]Stop{"LDWNE": {Kind: "S"}}}
	p := &Plan{X: x, anchor: 0, Stops: []ForecastStop{{Code: "LDWNE", A: 100, D: 150, BaseA: 100, BaseD: 150}}}
	q.chainAnchor(p, 90)
	if p.Stops[0].D != 150 || p.Chained {
		t.Fatalf("overwrote coherent dwell: %+v", p.Stops[0])
	}
}
func TestPeerGuardDoesNotChainWithoutObservedAnchor(t *testing.T) {
	q := NewTracker()
	for _, v := range []int64{60, 66, 72, 78, 84} {
		addSample(q.Dwells, "S/LDWNE", v)
	}
	for _, v := range []int64{32, 38, 44} {
		addSample(q.Runs, "LDWNE/SMONT", v)
	}
	x := &TrackedTrain{Direction: "S", Stops: map[string]Stop{"LDWNE": {Kind: "S"}, "SMONT": {Kind: "S"}}}
	p := &Plan{X: x, anchor: -1, Stops: []ForecastStop{{Code: "LDWNE", A: 110, D: 110}, {Code: "SMONT", A: 160, D: 180}}}
	q.chainAnchor(p, 100)
	q.chainForward(p, []*Plan{p}, 100)
	if p.Stops[0].D != 110 || p.Stops[1].A != 160 || p.Chained {
		t.Fatalf("chained from an invented anchor: %+v", p.Stops)
	}
}
