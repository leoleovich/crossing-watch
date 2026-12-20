package native

import "testing"

func TestObservedOpposingAmberBeforeReleaseKeepsOneSupportedCycle(t *testing.T) {
	starter := gateCandidate{id: "a", direction: "S", amber: 100, clear: 220, passage: 220, sigma: 25}
	tail := gateCandidate{id: "b", direction: "N", amber: 242, clear: 326, passage: 326, sigma: 25}
	p := crossingGateParams("lansdowne", nil) // nominal first release 242.8
	for _, tc := range []struct {
		name            string
		amber           float64
		confirmed       bool
		direction       string
		wantWindowCount int
		wantUnavailable bool
	}{
		{"overlap witnessed", 242, true, "N", 1, false},
		{"overlap forecast only", 242, false, "N", 1, true},
		{"same direction", 242, true, "S", 1, true},
		{"observed valid reopening", 265, true, "N", 2, false},
		{"under minimum but no overlap", 254, true, "N", 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tail.amber = tc.amber
			tail.observedTriggerAmber = tc.confirmed
			tail.direction = tc.direction
			rows, holds := fitGateCycles([]gateCandidate{starter, tail}, p, 0.9, map[string]bool{"a": true, "b": true}, false)
			if len(rows) != tc.wantWindowCount || rows[len(rows)-1].Unsupported != tc.wantUnavailable || len(holds) != 0 {
				t.Fatalf("rows=%+v holds=%v", rows, holds)
			}
			if tc.name == "overlap witnessed" && (len(rows[0].IDs) != 2 || rows[0].Start != starter.amber || rows[0].End != tail.clear+p.release) {
				t.Fatalf("observed clock moved or membership lost: %+v", rows)
			}
			if len(rows) == 2 && rows[1].Start-rows[0].End < 20 {
				t.Fatalf("invented a short opening: %+v", rows)
			}
		})
	}
}

func TestObservedOpposingAmberIsSourcedFromAvailableMovement(t *testing.T) {
	input := GateInput{
		Issue: 245, Directions: map[string]string{"a": "S", "b": "N"},
		Forecasts: map[string]map[Key]Estimate{
			"a": {{Code: "cx", Event: "serpentine"}: {224, 204, 244}},
			"b": {{Code: "cx", Event: "serpentine"}: {324, 304, 344}},
		},
		Stamps: map[string]map[Key]float64{
			"a": {{Code: "GCDK", Event: "D"}: 82},
			"b": {{Code: "SIDNY", Event: "D"}: 217},
		},
		Theta: .6,
	}
	windows, _ := GateForecast(input)
	long := windows["serpentine"]
	if len(long) != 1 || long[0].Unsupported || len(long[0].IDs) != 2 {
		t.Fatalf("plausible amber inside existing closure was not fitted: %+v", long)
	}
	input.Issue = 235 // protective check for clocks later than the issue time
	windows, _ = GateForecast(input)
	if rows := windows["serpentine"]; len(rows) != 1 || !rows[0].Unsupported {
		t.Fatalf("future amber was treated as confirmed: %+v", rows)
	}
}

func TestObservedOpposingAmberDoesNotJumpAnInterveningTrain(t *testing.T) {
	a := gateCandidate{id: "a", direction: "S", amber: 100, clear: 220, passage: 220, sigma: 25}
	x := gateCandidate{id: "x", direction: "S", amber: 212, clear: 305, passage: 305, sigma: 25}
	b := gateCandidate{id: "b", direction: "N", amber: 242, clear: 326, passage: 326, sigma: 25, observedTriggerAmber: true}
	rows, holds := fitGateCycles([]gateCandidate{a, x, b}, crossingGateParams("lansdowne", nil), 0.9, map[string]bool{"a": true, "x": true, "b": true}, false)
	if len(rows) != 1 || !rows[0].Unsupported || len(rows[0].IDs) != 3 || len(holds) != 0 {
		t.Fatalf("intervening train did not retain the unsupported span: rows=%+v holds=%v", rows, holds)
	}
}
