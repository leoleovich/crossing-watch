package native

import "testing"

// Every unavailable span names the rule that withheld it, so a hidden train can be traced to its
// cause (CW-05, CW-08). The reason never changes the forecast itself.
func TestGateUnavailableSpanNamesItsCause(t *testing.T) {
	p := crossingGateParams("serpentine", nil)
	south := gateCandidate{id: "s1", direction: "S", amber: 100, clear: 240, passage: 240, sigma: 5}
	north := gateCandidate{id: "n1", direction: "N", amber: 150, clear: 290, passage: 290, sigma: 5}
	cases := []struct {
		name   string
		in     []gateCandidate
		locked map[string]bool
		hold   bool
		want   string
	}{
		{"third train inside a full cycle", []gateCandidate{south, north,
			{id: "s2", direction: "S", amber: 280, clear: 400, passage: 400, sigma: 5, observedTriggerAmber: true}},
			map[string]bool{"s2": true}, true, gateReasonFullCycle},
		{"same-direction follower inside a cycle", []gateCandidate{south,
			{id: "s2", direction: "S", amber: 230, clear: 380, passage: 380, sigma: 5, observedTriggerAmber: true}},
			map[string]bool{"s2": true}, true, gateReasonSameDirection},
		{"opposing closing under the minimum opening", []gateCandidate{south,
			{id: "n2", direction: "N", amber: 270, clear: 410, passage: 410, sigma: 5, observedTriggerAmber: true}},
			map[string]bool{"n2": true}, true, gateReasonUnderMinimum},
		{"queue fit without holds", []gateCandidate{south,
			{id: "s2", direction: "S", amber: 230, clear: 380, passage: 380, sigma: 5, observedTriggerAmber: true}},
			map[string]bool{}, false, gateReasonNoHold},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rows, _ := fitGateCycles(c.in, p, 0.6, c.locked, c.hold)
			last := rows[len(rows)-1]
			if !last.Unsupported || last.Reason != c.want {
				t.Fatalf("want unavailable %q, got %+v", c.want, rows)
			}
			for _, w := range rows {
				if !w.Unsupported && w.Reason != "" {
					t.Fatalf("supported cycle carries a reason: %+v", w)
				}
			}
		})
	}
	t.Run("a later conflict keeps the span's first cause", func(t *testing.T) {
		in := []gateCandidate{south, north,
			{id: "s2", direction: "S", amber: 280, clear: 400, passage: 400, sigma: 5, observedTriggerAmber: true},
			{id: "n2", direction: "N", amber: 390, clear: 520, passage: 520, sigma: 5, observedTriggerAmber: true}}
		rows, _ := fitGateCycles(in, p, 0.6, map[string]bool{"s2": true, "n2": true}, true)
		last := rows[len(rows)-1]
		if !last.Unsupported || len(last.IDs) != 4 || last.Reason != gateReasonFullCycle {
			t.Fatalf("want one span of four trains caused by the full cycle, got %+v", rows)
		}
	})
}

func TestUnavailableReasonReachesTheForecast(t *testing.T) {
	const now = 1800000000
	in := GateInput{
		Issue: now, Theta: .6, Directions: map[string]string{"E1": "S", "E2": "S"},
		Forecasts: map[string]map[Key]Estimate{
			"E1": {{Code: "cx", Event: "lansdowne"}: {now + 30, now + 25, now + 35, 10}},
			"E2": {{Code: "cx", Event: "lansdowne"}: {now + 60, now + 55, now + 65, 10}},
		},
		Stamps: map[string]map[Key]float64{"E2": {{Code: "GCDK", Event: "A"}: now - 10}},
	}
	w, _ := GateForecast(in)
	found := false
	for _, x := range w["lansdowne"] {
		if x.Unsupported {
			found = true
			if x.Reason == "" {
				t.Fatalf("unavailable span without a reason: %+v", w["lansdowne"])
			}
		}
	}
	if !found {
		t.Fatalf("fixture: expected an unavailable span, got %+v", w["lansdowne"])
	}
}
