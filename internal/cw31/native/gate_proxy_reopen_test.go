package native

import "testing"

func TestReconcileProxyReopening(t *testing.T) {
	const cx = "serpentine"
	a := gateCandidate{id: "E001|fixture", direction: "N", amber: 300, clear: 450, passage: 450, sigma: 20, observedTriggerAmber: true}
	b := gateCandidate{id: "E002|fixture", direction: "S", amber: 464, clear: 620, passage: 620, sigma: 25, observedTriggerAmber: true}
	p := preparedGate{in: GateInput{Issue: 465, Stamps: map[string]map[Key]float64{a.id: {{Code: "SMONT", Event: "D"}: 432}}}, params: map[string]gateParams{cx: crossingGateParams(cx, nil)},
		seen: gateSets{cx: map[string]bool{}}, knownTrigger: gateTimes{cx: map[string]float64{a.id: 275, b.id: 446}}}
	for _, tc := range []struct {
		name   string
		change func(*gateCandidate)
		want   bool
	}{
		{"short proxy overlap with time to reopen", nil, true},
		{"actual continuous-looking early trigger", func(b *gateCandidate) { b.amber = 420 }, false},
		{"insufficient warning after reopening", func(b *gateCandidate) { b.passage = 570; b.clear = 570 }, false},
		{"missing observed trigger", func(b *gateCandidate) { b.observedTriggerAmber = false }, false},
		{"same direction", func(b *gateCandidate) { b.direction = "N" }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			x := b
			if tc.change != nil {
				tc.change(&x)
			}
			got := p.reconcileProxyReopening(cx, []gateCandidate{a, x})
			if tc.want {
				if got[1].amber < got[0].clear+p.params[cx].release+gateMinOpen || got[1].passage != x.passage {
					t.Fatalf("failed to fit supported reopening: %+v", got)
				}
				w, holds := fitGateCycles(got, p.params[cx], .6, map[string]bool{a.id: true, b.id: true}, true)
				if len(w) != 2 || w[0].Unsupported || w[1].Unsupported || len(holds) > 0 || w[1].Start-w[0].End < gateMinOpen {
					t.Fatalf("reopening not preserved: %+v %v", w, holds)
				}
			} else if got[1] != x {
				t.Fatalf("changed unsupported separation: %+v", got)
			}
		})
	}
}

func TestReconcileProxyReopeningRequiresRecentFirstAndSecondApproachEvidence(t *testing.T) {
	const cx = "serpentine"
	a := gateCandidate{id: "E001|fixture", direction: "N", amber: 300, clear: 450, passage: 450, sigma: 20}
	b := gateCandidate{id: "E002|fixture", direction: "S", amber: 464, clear: 620, passage: 620, sigma: 25}
	p := preparedGate{in: GateInput{Issue: 460, Stamps: map[string]map[Key]float64{
		a.id: {{Code: "SMONT", Event: "D"}: 432},
		b.id: {{Code: "GCDK", Event: "A"}: 420},
	}}, params: map[string]gateParams{cx: crossingGateParams(cx, nil)}, seen: gateSets{cx: map[string]bool{}},
		estimatedTrigger: gateTimes{cx: map[string]float64{b.id: 446}}}
	if got := p.reconcileProxyReopening(cx, []gateCandidate{a, b}); got[1].amber <= b.amber {
		t.Fatalf("advance-only evidence did not predict reopening: %+v", got)
	}
	p.in.Stamps[b.id][Key{Code: "GCDK", Event: "A"}] = 200
	if got := p.reconcileProxyReopening(cx, []gateCandidate{a, b}); got[1] != b {
		t.Fatalf("stale second movement produced opening: %+v", got)
	}
	p.in.Stamps[b.id][Key{Code: "GCDK", Event: "A"}] = 420
	p.in.Stamps[a.id][Key{Code: "SMONT", Event: "D"}] = 200
	if got := p.reconcileProxyReopening(cx, []gateCandidate{a, b}); got[1] != b {
		t.Fatalf("stale first movement produced opening: %+v", got)
	}
}
