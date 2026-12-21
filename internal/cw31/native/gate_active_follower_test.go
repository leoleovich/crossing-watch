package native

import "testing"

func TestRecoverActiveOpposingFollower(t *testing.T) {
	const cx = "serpentine"
	for _, tc := range []struct {
		name    string
		mutate  func(*GateInput, map[string][]GateWindow, map[string]Train)
		recover bool
	}{
		{"observed trigger after previous release", nil, true},
		{"previous release not elapsed", func(in *GateInput, _ map[string][]GateWindow, _ map[string]Train) { in.Issue = 1120 }, false},
		{"missing departure", func(in *GateInput, _ map[string][]GateWindow, _ map[string]Train) {
			delete(in.Stamps["a"], Key{Code: "SMONT", Event: "D"})
		}, false},
		{"unknown second trigger", func(in *GateInput, _ map[string][]GateWindow, _ map[string]Train) { delete(in.Stamps, "b") }, false},
		{"follower already due", func(in *GateInput, _ map[string][]GateWindow, _ map[string]Train) { in.Issue = 1285 }, false},
		{"first is express", func(_ *GateInput, _ map[string][]GateWindow, tr map[string]Train) { tr["a"] = Train{Kind: "Train"} }, false},
		{"three candidates", func(_ *GateInput, w map[string][]GateWindow, _ map[string]Train) {
			w[cx][0].IDs = append(w[cx][0].IDs, "c")
		}, false},
		{"second release is ambiguous", func(_ *GateInput, w map[string][]GateWindow, _ map[string]Train) { w[cx][0].End += 5 }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := GateInput{Issue: 1260, Directions: map[string]string{"a": "N", "b": "S"},
				Stamps: map[string]map[Key]float64{
					"a": {{Code: "SMONT", Event: "D"}: 1100, {Code: "LDWNE", Event: "A"}: 1136},
					"b": {{Code: "GCDK", Event: "D"}: 1136},
				}, Forecasts: map[string]map[Key]Estimate{"b": {{Code: "cx", Event: cx}: {1280}}}}
			trains := map[string]Train{"a": {Kind: "DART"}, "b": {Kind: "DART"}}
			w := map[string][]GateWindow{cx: {{Start: 1000, End: 1300.1, IDs: []string{"a", "b"}, Unsupported: true, Reason: gateReasonUnderMinimum}}}
			if tc.mutate != nil {
				tc.mutate(&in, w, trains)
			}
			recoverActiveOpposingFollower(in, w, nil, trains)
			q := w[cx][0]
			if tc.recover {
				if q.Unsupported || len(q.IDs) != 1 || q.IDs[0] != "b" || q.Start != 1154.2 || q.End != 1300.1 {
					t.Fatalf("bad recovery %+v", q)
				}
			} else if !q.Unsupported {
				t.Fatalf("ineligible conflict rescued %+v", q)
			}
		})
	}
}
