package native

import (
	"math"
	"testing"
)

func TestGateSameDirectionObservedAmberBeforeQueuedWindow(t *testing.T) {
	const anchor = 1800000000
	// The first train clears at +160.1. An observed amber at +175
	// leaves <20 s; at +181 it leaves >20 s. Both precede the queued
	// second train's estimate at +190.1. The unsupported span must
	// cover that amber, not start after it.
	for _, amber := range []float64{175, 181, 195} {
		in := GateInput{
			Issue: anchor + 180, Theta: .6,
			Directions: map[string]string{"E0": "S", "E1": "S", "E2": "S"},
			Forecasts: map[string]map[Key]Estimate{
				"E0": {{Code: "cx", Event: "serpentine"}: {anchor + 140, anchor + 135, anchor + 145, 5}},
				"E1": {{Code: "cx", Event: "serpentine"}: {anchor + 180, anchor + 175, anchor + 185, 5}},
				"E2": {{Code: "cx", Event: "serpentine"}: {anchor + 260, anchor + 255, anchor + 265, 5}},
			},
			Stamps: map[string]map[Key]float64{"E2": {{Code: "GCDK", Event: "D"}: anchor + amber - 18.2}},
		}
		ws, h, tier, _ := gateForecastTier(in)
		if tier != "holds" {
			t.Fatalf("reject regression hidden by fallback: %s", tier)
		}
		windows := ws["serpentine"]
		t.Logf("amber=+%g windows=%+v held=%+v", amber, windows, h["serpentine"])
		seen := map[string]int{}
		for i, w := range windows {
			if i > 0 && w.Start-windows[i-1].End < gateMinOpen-1e-6 {
				t.Fatalf("unsupported opening gap: %+v", windows)
			}
			for _, id := range w.IDs {
				seen[id]++
				if id == "E2" && (w.Start > anchor+amber+1e-6 || !w.Unsupported || w.End <= anchor+amber) {
					t.Fatalf("locked amber at +%g not covered; windows=%+v", amber, windows)
				}
			}
		}
		if len(seen) != 3 || seen["E0"] != 1 || seen["E1"] != 1 || seen["E2"] != 1 {
			t.Fatalf("membership changed: %+v", seen)
		}
		if amber < 180.1 && len(windows) != 1 {
			t.Fatalf("subminimum gap not absorbed: %+v", windows)
		}
		if amber >= 180.1 && len(windows) != 2 {
			t.Fatalf("legitimate gap not preserved: %+v", windows)
		}
		if amber == 181 && math.Abs(windows[1].Start-(anchor+amber)) > 1e-6 {
			t.Fatalf("valid gap must end at the observed amber: %+v", windows)
		}
	}
}

func TestGateUnavailableBacktracksOnlyOverSubminimumGaps(t *testing.T) {
	for _, gap := range []float64{19, 20, 21} {
		in := []GateWindow{
			{Start: 0, End: 80, IDs: []string{"a"}},
			{Start: 105, End: 160, IDs: []string{"b"}},
			{Start: 205, End: 280, IDs: []string{"c"}},
		}
		out := unavailableWith(in, gateCandidate{id: "d", amber: 160 + gap, clear: 270}, 20)
		want := 3
		if gap < gateMinOpen {
			want = 2
		}
		if len(out) != want || out[0].Start != 0 || out[0].End != 80 || out[0].Unsupported || !out[len(out)-1].Unsupported {
			t.Fatalf("gap %v: preceding valid spans changed: %+v", gap, out)
		}
		if len(out) == 3 && out[2].Start != 160+gap {
			t.Fatalf("gap %v: supported opening lost: %+v", gap, out)
		}
		if len(out) == 2 && (out[1].Start != 105 || len(out[1].IDs) != 3) {
			t.Fatalf("gap %v: short opening survived: %+v", gap, out)
		}
	}
}

func TestGateObservedAmberBeforeQueuedWindowWithRegularHeadways(t *testing.T) {
	const now = 1800000000
	const cx = "lansdowne"
	in := GateInput{Issue: now + 325, Theta: .6, Directions: map[string]string{"P0": "S", "E1": "S", "E2": "S"}, Forecasts: map[string]map[Key]Estimate{
		"P0": {{Code: "cx", Event: cx}: {now + 140, now + 135, now + 145, 5}},
		"E1": {{Code: "cx", Event: cx}: {now + 323, now + 318, now + 328, 5}},
		"E2": {{Code: "cx", Event: cx}: {now + 506, now + 501, now + 511, 5}},
	}, Stamps: map[string]map[Key]float64{"E2": {{Code: "GCDK", Event: "A"}: now + 325 - 5.5}},
		PredictEvent: func(id string, _ Key) (float64, bool) { return now + 242.2, id == "P0" }}
	ws, h, tier, _ := gateForecastTier(in)
	t.Logf("Regular headways: tier=%s windows=%+v held=%v", tier, ws[cx], h[cx])
	for _, w := range ws[cx] {
		if containsID(w.IDs, "E2") && w.Start > now+325+1e-6 {
			t.Fatalf("observed closing delayed to +%g", w.Start-now)
		}
	}
}
