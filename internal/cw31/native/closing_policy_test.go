package native

import (
	"reflect"
	"testing"
)

func TestClosingPolicyChoosesEarliestSupportedMember(t *testing.T) {
	const cx = "sydney"
	const a, b, c = "south", "north", "long-distance"
	arrival := Key{Code: "cx", Event: cx}
	in := GateInput{Issue: 1000, Directions: map[string]string{a: "S", b: "N", c: "S"},
		Forecasts: map[string]map[Key]Estimate{a: {arrival: {1250}}, b: {arrival: {1280}}, c: {arrival: {1260}}},
		Stamps:    map[string]map[Key]float64{}}
	trains := map[string]Train{a: {ID: a, Kind: "DART"}, b: {ID: b, Kind: "DART"}, c: {ID: c, Kind: "Train"}}
	for _, tc := range []struct {
		name        string
		ids         []string
		unavailable bool
		want        float64
	}{
		{"solo", []string{a}, false, 1170},
		{"pair second constrains earliest start", []string{a, b}, false, 1135},
		{"already-accepted mixed cycle", []string{a, b, c}, false, 1115},
		{"unsupported conflict unchanged", []string{a, b, c}, true, 1105},
	} {
		w := []GateWindow{{Start: 1105, End: 1310, IDs: tc.ids, Unsupported: tc.unavailable}}
		crossingProfileFor(cx).refineClosingStarts(in, cx, w, trains, 0, nil, func(id string, k Key) Estimate {
			if id != a || k != (Key{Code: "SMONT", Event: "D"}) {
				t.Fatalf("unexpected lookup %s %+v", id, k)
			}
			return Estimate{1160}
		})
		if w[0].Start != tc.want || w[0].End != 1310 || w[0].Unsupported != tc.unavailable || !reflect.DeepEqual(w[0].IDs, tc.ids) {
			t.Errorf("%s: got %+v want start %v", tc.name, w[0], tc.want)
		}
	}
}

func TestClosingPolicyPreservesObservedEvidenceAndMemberOrderIndependence(t *testing.T) {
	const cx = "sydney"
	x, y := "a", "b"
	k := Key{Code: "cx", Event: cx}
	in := GateInput{Issue: 1000, Directions: map[string]string{x: "S", y: "N"}, Forecasts: map[string]map[Key]Estimate{x: {k: {1250}}, y: {k: {1280}}}, Stamps: map[string]map[Key]float64{}}
	trains := map[string]Train{x: {ID: x, Kind: "DART"}, y: {ID: y, Kind: "DART"}}
	for _, ids := range [][]string{{x, y}, {y, x}} {
		w := []GateWindow{{Start: 1105, End: 1310, IDs: ids}}
		crossingProfileFor(cx).refineClosingStarts(in, cx, w, trains, 0, nil, func(string, Key) Estimate { return Estimate{1160} })
		if w[0].Start != 1135 || !reflect.DeepEqual(w[0].IDs, ids) {
			t.Fatalf("order affected forecast: %+v", w)
		}
	}
	in.Stamps[x] = map[Key]float64{Key{Code: "SMONT", Event: "D"}: 950, Key{Code: "SIDNY", Event: "A"}: 990}
	w := []GateWindow{{Start: 1105, End: 1310, IDs: []string{x, y}}}
	crossingProfileFor(cx).refineClosingStarts(in, cx, w, trains, 0, nil, func(string, Key) Estimate {
		t.Fatal("already-observed passage must not use a forecast")
		return Estimate{}
	})
	if w[0].Start != 1105 {
		t.Fatalf("observed passage cycle moved: %+v", w)
	}
}

func TestConfiguredBoardEvidenceOnlyMovesAnUpcomingClosure(t *testing.T) {
	const id = "local"
	const cx = "sandymount"
	in := GateInput{Issue: 1000, Directions: map[string]string{id: "S"}, Forecasts: map[string]map[Key]Estimate{id: {{Code: "cx", Event: cx}: {1214}}}}
	for _, tc := range []struct {
		name    string
		prevEnd float64
		seen    int64
		want    float64
	}{
		{"fresh board", 980, 999, 1040}, {"20s open floor", 1035, 999, 1055}, {"stale board", 980, 900, 1069},
	} {
		train := Train{ID: id, Direction: "S", Kind: "DART", Boards: []Board{{Station: "LDWNE", LastLocation: "Departed Grand Canal Dock", Seen: tc.seen, ExpectedArrival: 1040}}}
		windows := []GateWindow{{Start: tc.prevEnd - 50, End: tc.prevEnd, IDs: []string{"prev"}}, {Start: 1069, End: 1250, IDs: []string{id}}}
		crossingProfileFor(cx).refineClosingStarts(in, cx, windows, map[string]Train{id: train}, 0, nil, nil)
		if windows[1].Start != tc.want || windows[1].End != 1250 {
			t.Errorf("%s: %+v", tc.name, windows[1])
		}
	}
}

func TestClosingRefreshGuardUsesWholeCycleMembership(t *testing.T) {
	const cx = "sydney"
	ids := []string{"north", "south", "nonstop"}
	initial := []Window{{Start: 790, End: 1120, Members: []Member{{ID: ids[1], ETA: 975}, {ID: ids[2], ETA: 1010}, {ID: ids[0], ETA: 1020}}}}
	h := makeClosingHistory(800, initial)
	original := []GateWindow{{Start: 850, End: 1120, IDs: ids}}
	revised := []GateWindow{{Start: 920, End: 1120, IDs: ids}}
	cross := map[string]map[Key]Estimate{}
	for _, id := range ids {
		cross[id] = map[Key]Estimate{{Code: "cx", Event: cx}: {1000}}
	}
	h.protect(900, 0, original, revised, cross, nil, cx)
	if revised[0].Start != 850 {
		t.Fatal("adjustment introduced an open flash")
	}
	h.protect(925, 0, original, revised, cross, nil, cx)
	if revised[0].Start != 850 {
		t.Fatal("no extra changes after window starts")
	}
	revised[0].Start = 920
	original[0].Start = 910
	h.protect(900, 0, original, revised, cross, nil, cx)
	if revised[0].Start != 920 {
		t.Fatal("stock itself reopened; do not veto its correction")
	}
}

func TestConfiguredReferenceTriggerMarkers(t *testing.T) {
	for _, q := range []struct {
		cross, dir string
		want       Key
		present    bool
	}{
		{"lansdowne", "S", Key{Code: "GCDK", Event: "A"}, true},
		{"serpentine", "S", Key{Code: "GCDK", Event: "D"}, true},
		{"serpentine", "N", Key{Code: "SIDNY", Event: "D"}, true},
		{"merrion", "N", Key{}, false},
		{"lansdowne", "N", Key{}, false},
	} {
		k, ok := gateTrigger(q.cross, q.dir)
		if ok != q.present || k != q.want {
			t.Errorf("%s %s: %v %v", q.cross, q.dir, k, ok)
		}
	}
}

func TestClosingProfileUsesSameAlgorithmAtEveryCrossing(t *testing.T) {
	if len(CrossingOrder) != len(crossingProfiles) {
		t.Fatal("each monitored crossing needs exactly one profile")
	}
	for _, cx := range CrossingOrder {
		t.Run(cx, func(t *testing.T) {
			profile, ok := crossingProfiles[cx]
			if !ok || profile.headway[0] <= 0 || profile.headway[1] <= 0 {
				t.Fatal("missing or incomplete crossing profile")
			}
			// Give every crossing the same synthetic marker and rule.
			// No crossing ID needs its own closing-time implementation.
			marker := Key{Code: "TEST", Event: "D"}
			profile.direction = map[string]directionProfile{"S": {closing: []closingPolicy{{
				marker: closingMarker{key: marker}, lookahead: 600, maxAdvance: 30, trainKind: "DART",
			}}}}
			const id = "synthetic"
			in := GateInput{Issue: 1000, Directions: map[string]string{id: "S"},
				Forecasts: map[string]map[Key]Estimate{id: {{Code: "cx", Event: cx}: {1250}, marker: {1090}}}}
			w := []GateWindow{{Start: 1105, End: 1290, IDs: []string{id}}}
			profile.refineClosingStarts(in, cx, w, map[string]Train{id: {ID: id, Kind: "DART"}}, 0, nil, nil)
			if w[0].Start != 1090 || w[0].End != 1290 || !reflect.DeepEqual(w[0].IDs, []string{id}) {
				t.Fatalf("shared rule did not change just the start: %+v", w[0])
			}
		})
	}
}
