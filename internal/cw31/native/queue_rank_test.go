package native

import "testing"

func TestQueueRankOnlySwapsAdjacentUnobservedNearTie(t *testing.T) {
	p := crossingGateParams("lansdowne", nil)
	a := gateCandidate{id: "a", direction: "S", amber: 100, clear: 220, passage: 220, sigma: 25}
	b := gateCandidate{id: "b", direction: "S", amber: 110, clear: 230, passage: 230, sigma: 25}
	c := gateCandidate{id: "c", direction: "N", amber: 105, clear: 225, passage: 225, sigma: 25}
	for _, tc := range []struct {
		name   string
		rows   []gateCandidate
		locked map[string]bool
		first  string
	}{
		{"near tie", []gateCandidate{a, b}, nil, "b"},
		{"observed leader", []gateCandidate{a, b}, map[string]bool{"a": true}, "a"},
		{"intervening opposite train", []gateCandidate{a, c, b}, nil, "a"},
		{"not near", []gateCandidate{a, {id: "b", direction: "S", amber: 170, clear: 290, passage: 290, sigma: 25}}, nil, "a"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			n := &narrowState{issue: 0, stock: map[gateJoinPair]narrowDecision{}, queueRank: gateJoinPair{"b", "a"}}
			w, _ := fitGateCyclesNarrow(tc.rows, p, .6, tc.locked, true, n)
			if len(w) == 0 || len(w[0].IDs) == 0 || w[0].IDs[0] != tc.first {
				t.Fatalf("queue order: %+v", w)
			}
			for i := 1; i < len(w); i++ {
				if !w[i-1].Unsupported && !w[i].Unsupported && w[i].Start-w[i-1].End < 20 {
					t.Fatalf("short opening: %+v", w)
				}
			}
		})
	}
}

func TestQueueRankPropagatesSameTrackOrderAcrossRoute(t *testing.T) {
	a, b := "E001|fixture", "E002|fixture"
	in := GateInput{Issue: 0, Directions: map[string]string{a: "S", b: "S"}, Forecasts: map[string]map[Key]Estimate{a: {}, b: {}}, Theta: .6, queueRank: gateJoinPair{b, a}}
	for i, cx := range gateRoute("S") {
		x := 300 + float64(i*100)
		in.Forecasts[a][Key{Code: "cx", Event: cx}] = Estimate{x, x - 50, x + 50, 8}
		in.Forecasts[b][Key{Code: "cx", Event: cx}] = Estimate{x + 10, x - 40, x + 60, 8}
	}
	w, h := GateForecast(in)
	prevA, prevB := 0.0, 0.0
	for _, cx := range gateRoute("S") {
		x, xok := coordinateVisiblePassage(in, h, cx, a)
		y, yok := coordinateVisiblePassage(in, h, cx, b)
		if !xok || !yok || y >= x || x <= prevA || y <= prevB {
			t.Fatalf("route order at %s: %v %v, %v", cx, x, y, w[cx])
		}
		if len(w[cx]) != 2 || w[cx][0].Unsupported || w[cx][1].Unsupported || w[cx][1].Start-w[cx][0].End < 20 {
			t.Fatalf("unsupported or short opening %s: %+v", cx, w[cx])
		}
		prevA, prevB = x, y
	}
}
