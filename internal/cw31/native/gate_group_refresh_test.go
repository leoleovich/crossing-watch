package native

import (
	"slices"
	"testing"
)

func TestGroupingRefreshRequiresCurrentOverlap(t *testing.T) {
	p := baseGateParams(140, 25, 0, 0)
	row := gateCandidate{id: "a", direction: "S", amber: 100, clear: 250, passage: 250, sigma: 50}
	opposite := gateCandidate{id: "b", direction: "N", amber: 265, clear: 365, passage: 365, sigma: 50}
	hint := gateJoinPair{"a", "b"}
	check := func(w []GateWindow) bool {
		return len(w) > 0 && !w[0].Unsupported && slices.Equal(w[0].IDs, []string{"a", "b"})
	}
	stock, _ := fitGateCycles([]gateCandidate{row, opposite}, p, .6, nil, true)
	if check(stock) {
		t.Fatal("fixture should start below the ordinary join threshold")
	}
	retry, _ := fitGateCycles([]gateCandidate{row, opposite}, p, .6, nil, true, hint)
	if !check(retry) {
		t.Fatal("a prior pair with current nominal overlap should remain eligible")
	}
	for _, lock := range []string{"a", "b"} {
		locked, _ := fitGateCycles([]gateCandidate{row, opposite}, p, .6, map[string]bool{lock: true}, true, hint)
		if check(locked) {
			t.Fatal("retry must not change a locked train")
		}
	}
	wrong, _ := fitGateCycles([]gateCandidate{row, opposite}, p, .6, nil, true, gateJoinPair{"a", "x"})
	if check(wrong) {
		t.Fatal("retry must not apply to a different train")
	}
	opposite.amber = 290
	apart, _ := fitGateCycles([]gateCandidate{row, opposite}, p, .6, nil, true, hint)
	if check(apart) {
		t.Fatal("a prior pair without a current overlap must not merge")
	}
}

func TestGroupingRefreshRechecksEvidenceAndGap(t *testing.T) {
	const cx = "lansdowne"
	k := Key{Code: "cx", Event: cx}
	trigger, _ := gateTrigger(cx, "S")
	makeInput := func() GateInput {
		return GateInput{Issue: 1000, Directions: map[string]string{"a": "S", "b": "N", "c": "S"},
			Forecasts: map[string]map[Key]Estimate{"a": {k: {1210}}, "b": {k: {1300}}, "c": {k: {1340}, trigger: {1200}}},
			Stamps:    map[string]map[Key]float64{},
		}
	}
	kinds := map[string]Train{"a": {Kind: "Train"}, "b": {Kind: "DART"}, "c": {Kind: "DART"}}
	old := groupingHistory{issue: 950, windows: map[string][]GateWindow{cx: {
		{Start: 1020, End: 1310, IDs: []string{"a", "b"}},
		{Start: 1340, End: 1430, IDs: []string{"c"}},
	}}, estimates: makeInput().Forecasts, holds: gateTimes{cx: {"c": 1400}}}
	in := makeInput()
	current := map[string][]GateWindow{cx: {
		{Start: 1010, End: 1260, IDs: []string{"a"}},
		{Start: 1290, End: 1390, IDs: []string{"c", "b"}},
	}}
	r, ok := old.retry(in, current, kinds)
	if !ok || r.crossing != cx || r.pair != (gateJoinPair{"a", "b"}) {
		t.Fatalf("expected a fresh three-train retry, got %+v %v", r, ok)
	}
	alternate := map[string][]GateWindow{cx: {
		{Start: 1010, End: 1320, IDs: []string{"a", "b"}},
		{Start: 1350, End: 1425, IDs: []string{"c"}},
	}}
	if !r.accepts(alternate, gateTimes{cx: {"c": 1400}}, in) {
		t.Fatal("valid current re-solve was rejected")
	}
	alternate[cx][1].Start = 1339
	if r.accepts(alternate, gateTimes{cx: {"c": 1400}}, in) {
		t.Fatal("retry introduced a sub-20-second opening")
	}
	alternate[cx][1].Start = 1350
	alternate[cx][0].Start++
	if r.accepts(alternate, gateTimes{cx: {"c": 1400}}, in) {
		t.Fatal("retry advanced original closing")
	}
	alternate[cx][0].Start--
	if r.accepts(alternate, gateTimes{cx: {"c": 1500 + 30}}, in) {
		t.Fatal("retry accepted a much larger hold")
	}
	in.Stamps["c"] = map[Key]float64{trigger: 900}
	if _, ok := old.retry(in, current, kinds); ok {
		t.Fatal("observed approach must take precedence")
	}
	in.Stamps["c"] = nil
	in.Forecasts["c"][trigger] = Estimate{1230}
	if _, ok := old.retry(in, current, kinds); ok {
		t.Fatal("changed approach must take precedence")
	}
	in = makeInput()
	in.Issue = 1041
	if _, ok := old.retry(in, current, kinds); ok {
		t.Fatal("prior forecast expired")
	}
}

func TestGroupingRefreshKeepsDistinctFollowingCycle(t *testing.T) {
	p := baseGateParams(140, 25, 0, 0)
	in := []gateCandidate{
		{id: "first", direction: "S", amber: 100, clear: 250, passage: 250, sigma: 50},
		{id: "following", direction: "S", amber: 230, clear: 355, passage: 355, sigma: 30},
		{id: "opposing", direction: "N", amber: 265, clear: 365, passage: 365, sigma: 50},
	}
	a, _ := fitGateCycles(in, p, .6, nil, true)
	if len(a) != 2 || !slices.Equal(a[0].IDs, []string{"first"}) || !slices.Equal(a[1].IDs, []string{"following", "opposing"}) {
		t.Fatalf("ordinary threshold should swap the pairing: %+v", a)
	}
	b, h := fitGateCycles(in, p, .6, nil, true, gateJoinPair{"first", "opposing"})
	if len(b) != 2 || !slices.Equal(b[0].IDs, []string{"first", "opposing"}) ||
		!slices.Equal(b[1].IDs, []string{"following"}) || b[1].Start-b[0].End < 20 ||
		b[0].Start != a[0].Start || h["following"] <= 355 {
		t.Fatalf("expected unchanged first closing and a real predicted gap: %+v, %+v", b, h)
	}
}
