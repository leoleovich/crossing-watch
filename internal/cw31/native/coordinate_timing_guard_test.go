package native

import "testing"

func TestCoordinateCorrectionCannotAmplifySmallClockChangeIntoLargeHeldPassage(t *testing.T) {
	cx := CrossingOrder[0]
	const id = "E123|fixture"
	k := Key{Code: "cx", Event: cx}
	in := GateInput{Forecasts: map[string]map[Key]Estimate{id: {k: {1120, 1100, 1140}}}}
	out := GateInput{Forecasts: map[string]map[Key]Estimate{id: {k: {1125, 1105, 1145}}}}
	w := map[string][]GateWindow{cx: {{Start: 1000, End: 1260, IDs: []string{id}}}}
	if !coordinatePreservesPassageTiming(1000, in, out, w, w, nil, nil) {
		t.Fatal("ordinary five-second stock correction rejected")
	}
	if coordinatePreservesPassageTiming(1000, in, out, w, w, nil, map[string]map[string]float64{cx: {id: 1220}}) {
		t.Fatal("small inferred correction amplified into 100-second hold")
	}
	if coordinatePreservesPassageTiming(1000, in, out, w, w, map[string]map[string]float64{cx: {id: 1220}}, nil) {
		t.Fatal("small inferred correction removed a large stock hold")
	}
}

func TestCoordinateCorrectionCannotMoveUnchangedAdjacentClosing(t *testing.T) {
	for _, cx := range CrossingOrder {
		t.Run(cx, func(t *testing.T) {
			const a, b = "E101|fixture", "E102|fixture"
			key := Key{Code: "cx", Event: cx}
			in := GateInput{Directions: map[string]string{a: "S", b: "S"}, Forecasts: map[string]map[Key]Estimate{a: {key: {1078, 1060, 1090}}, b: {key: {1240, 1220, 1260}}}}
			out := GateInput{Directions: in.Directions, Forecasts: map[string]map[Key]Estimate{a: {key: {1084, 1066, 1096}}, b: {key: {1240, 1220, 1260}}}}
			old := map[string][]GateWindow{cx: {{Start: 950, End: 1100, IDs: []string{a}}, {Start: 1130, End: 1260, IDs: []string{b}}}}
			newer := map[string][]GateWindow{cx: {{Start: 950, End: 1106, IDs: []string{a}}, {Start: 1136, End: 1260, IDs: []string{b}}}}
			if coordinatePreservesAdjacentOnset(1000, in, out, old, newer, nil, nil) {
				t.Fatal("unrelated onset moved with release despite unchanged next passage")
			}
			if !coordinateRejectsAdjacentOnset(1000, 0, in, out, old, newer, nil, nil) {
				t.Fatal("safe stock fallback rejected")
			}
			other := CrossingOrder[0]
			if other == cx {
				other = CrossingOrder[1]
			}
			newer[other] = []GateWindow{{Start: 900, End: 1005, IDs: []string{a}}}
			if coordinateRejectsAdjacentOnset(1000, 0, in, out, old, newer, nil, nil) {
				t.Fatal("onset stability erased a supported active member on the route")
			}
			delete(newer, other)

			// A covered road closure may still lose its future ETA on fallback.
			k2 := Key{Code: "cx", Event: other}
			in.Forecasts[a][k2] = Estimate{1000.4, 980, 1020}
			out.Forecasts[a][k2] = Estimate{1001.1, 980, 1020}
			old[other] = []GateWindow{{Start: 900, End: 1030, IDs: []string{a}}}
			newer[other] = []GateWindow{{Start: 900, End: 1030, IDs: []string{a}}}
			if coordinateRejectsAdjacentOnset(1000, 0, in, out, old, newer, nil, nil) {
				t.Fatal("onset fallback erased serialized future passage on another crossing")
			}
			delete(old, other)
			delete(newer, other)
			delete(in.Forecasts[a], k2)
			delete(out.Forecasts[a], k2)

			out.Forecasts[b][key] = Estimate{1246, 1226, 1266}
			if !coordinatePreservesAdjacentOnset(1000, in, out, old, newer, nil, nil) {
				t.Fatal("independent next passage change rejected")
			}
			out.Forecasts[b][key] = in.Forecasts[b][key]
			if !coordinatePreservesAdjacentOnset(900, in, out, old, newer, nil, nil) {
				t.Fatal("future cycle's forecasts may legitimately evolve prior to closure")
			}
			newer[cx][1].Start = 1130
			if !coordinatePreservesAdjacentOnset(1000, in, out, old, newer, nil, nil) {
				t.Fatal("unchanged independently supported onset rejected")
			}
		})
	}
}

func TestCoordinateFuturePassageUsesSerializedChartBoundaries(t *testing.T) {
	const id = "E103|fixture"
	for _, offset := range []int{0, 3600} {
		n := 1000.0 + float64(offset)
		for _, cx := range CrossingOrder {
			k := Key{Code: "cx", Event: cx}
			old := map[string][]GateWindow{cx: {{Start: n - 100, End: n + 1850, IDs: []string{id}}}}
			for _, tc := range []struct {
				name          string
				before, after float64
				ok            bool
			}{
				{"rounded to now", 1.1, .4, false},
				{"above horizon", 1800.4, 1800.6, false},
				{"still future", 12.1, 1.1, true},
				{"already past remains", .4, -5, true},
				{"already outside horizon", 1801, 1805, true},
			} {
				t.Run(cx+"/"+tc.name, func(t *testing.T) {
					a := GateInput{Forecasts: map[string]map[Key]Estimate{id: {k: {n + tc.before, n + tc.before - 10, n + tc.before + 10}}}}
					b := GateInput{Forecasts: map[string]map[Key]Estimate{id: {k: {n + tc.after, n + tc.after - 10, n + tc.after + 10}}}}
					if got := coordinatePreservesFuturePassages(n, offset, a, b, old, old, nil, nil); got != tc.ok {
						t.Fatalf("offset %d: got %v want %v", offset, got, tc.ok)
					}
				})
			}
		}
	}
}
