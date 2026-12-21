package native

import "testing"

func TestReview22PredictedClosingIsNotObserved(t *testing.T) {
	const now = 1000
	in := GateInput{Issue: now, Theta: .6, Directions: map[string]string{"a": "N", "b": "N"},
		Forecasts: map[string]map[Key]Estimate{
			"a": {{Code: "cx", Event: "sydney"}: {1020, 1010, 1030}},
			"b": {{Code: "cx", Event: "sydney"}: {1125, 1115, 1135}},
		},
		Stamps: map[string]map[Key]float64{"b": {{Code: "SIDNY", Event: "D"}: 980}},
	}
	p := prepareGate(in)
	if !p.locked["sydney"]["b"] || p.observed["sydney"]["b"] {
		t.Fatalf("test needs route-lock without a local observation")
	}
	w, _ := GateForecast(in)
	cycles := w["sydney"]
	if len(cycles) != 1 || !cycles[0].Unsupported {
		t.Fatalf("test needs one unresolved cycle, got %+v", cycles)
	}
	if cycles[0].Reason != gateReasonRouteLocked {
		t.Fatalf("Sydney amber is inferred, not observed; only the train's downstream route lock is backed by an observed trigger at Serpentine: %+v", cycles[0])
	}
}
