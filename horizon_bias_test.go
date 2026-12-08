package main

import (
	"fmt"
	"strings"
	"testing"
)

func TestApproachLearnsOnlyFromCompletedOtherServicesAndKeepsNearTerm(t *testing.T) {
	c := crossings[1]
	var b approachBias
	const n int64 = 10000
	for i := 0; i < 6; i++ {
		id := fmt.Sprintf("old%d", i)
		raw := map[string][]Train{c.ID: {{ID: id, Direction: "S", ETA: n + 370, Basis: "Station forecast"}}}
		b.apply(raw, n, true, nil)
		if raw[c.ID][0].ETA != n+370 {
			t.Fatal(raw)
		}
	}
	running := map[string][]Train{c.ID: {{ID: "running", Direction: "S", ETA: n + 440, Basis: "Station forecast"}}}
	b.apply(running, n+100, true, nil)
	if running[c.ID][0].ETA != n+440 {
		t.Fatal("learned before actual movement", running)
	}
	for i := 0; i < 6; i++ {
		id := fmt.Sprintf("old%d", i)
		raw := map[string][]Train{c.ID: {{ID: id, Direction: "S", ETA: n + 460, Basis: observedPassageBasis}}}
		b.apply(raw, n+475, true, nil)
		if raw[c.ID][0].ETA != n+460 {
			t.Fatal("rewrote observed passage", raw)
		}
	}
	now := n + 500
	raw := map[string][]Train{c.ID: {
		{ID: "future", Direction: "S", ETA: now + c.Lead + 300, Basis: "Station forecast"},
		{ID: "near", Direction: "S", ETA: now + c.Lead + 55, Basis: "Station forecast"},
		{ID: "other-direction", Direction: "N", ETA: now + c.Lead + 300, Basis: "Station forecast"},
	}}
	if count := b.apply(raw, now, true, nil); count != 1 || raw[c.ID][0].ETA != now+c.Lead+370 ||
		!strings.Contains(raw[c.ID][0].Basis, "calibrated") || raw[c.ID][1].ETA != now+c.Lead+55 ||
		raw[c.ID][2].ETA != now+c.Lead+300 {
		t.Fatal(raw)
	}
	// An observed close approach trusts the newer position over a trend.
	near := map[string][]Train{c.ID: {{ID: "approaching", Direction: "S", ETA: now + c.Lead + 300}}}
	if b.apply(near, now, true, map[string]crossingProgress{"approaching": {"S", stations["LDWNE"]}}) != 0 ||
		near[c.ID][0].ETA != now+c.Lead+300 {
		t.Fatal(near)
	}
	served := map[string][]Train{c.ID: {{ID: "shadow", Direction: "S", ETA: now + c.Lead + 300}}}
	if count, metrics := b.evaluate(served, now, true, nil); count != 1 || len(metrics) != 1 ||
		served[c.ID][0].ETA != now+c.Lead+300 {
		t.Fatal("candidate leaked into live forecast", served, metrics)
	}

	if rawSamples := b.pending[approachKey{c.ID, "future"}]; len(rawSamples) != 1 || rawSamples[0].Model != now+c.Lead+300 {
		t.Fatal("model would train on its own adjustment", rawSamples)
	}
	if v := b.bias("S", "old0", 0, now+approachLookback); v != 0 {
		t.Fatal("old data retained", v)
	}
}
