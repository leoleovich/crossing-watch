package native

import (
	"testing"
)

// A slow second passage does not itself establish that the gate opened after
// the first train. Both the overlap and the already-seen first passage remain
// unchanged by the clock ticking past the speculative opening interval.
func TestConfirmedOverlappingPairDoesNotInventReopening(t *testing.T) {
	const cx = "serpentine"
	params := crossingGateParams(cx, nil)
	for _, direction := range []string{"N", "S"} {
		t.Run(direction, func(t *testing.T) {
			other := "N"
			if direction == "N" {
				other = "S"
			}
			a := gateCandidate{id: "E001|fixture", direction: direction, amber: 700, clear: 850, passage: 850, sigma: 5, observedTriggerAmber: true}
			b := gateCandidate{id: "E002|fixture", direction: other, amber: 867, clear: 1025, passage: 1025, sigma: 27, observedTriggerAmber: true}
			if b.amber >= a.clear+params.release {
				t.Fatal("fixture does not overlap")
			}
			for _, issue := range []float64{868, 880, 929, 974} {
				p := preparedGate{in: GateInput{Issue: issue}, params: map[string]gateParams{cx: params}, seen: gateSets{cx: map[string]bool{a.id: true}}, knownTrigger: gateTimes{cx: map[string]float64{b.id: b.amber - triggerOffset(other, params)}}}
				got := p.reconcileProxyReopening(cx, []gateCandidate{a, b})
				if len(got) != 2 || got[1] != b {
					t.Fatalf("issue %v: manufactured intervening reopening: %+v", issue, got)
				}
				w, held := fitGateCycles(got, params, .6, map[string]bool{a.id: true, b.id: true}, true)
				if len(w) != 1 || w[0].Unsupported || len(w[0].IDs) != 2 || w[0].Start != a.amber || w[0].End != b.clear+params.release || len(held) != 0 {
					t.Fatalf("issue %v: continuous pair inconsistent: %+v, holds %+v", issue, w, held)
				}
			}
		})
	}
}
