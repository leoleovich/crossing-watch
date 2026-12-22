package native

import "testing"

func TestRecoverMarkerFollower(t *testing.T) {
	const now = 1000.0
	const cx = "sandymount"
	for _, tc := range []struct {
		name   string
		change func(*GateInput, map[string][]GateWindow, map[string]Train)
		want   bool
	}{
		{"observed approach and physical gap", nil, true},
		{"missing marker", func(in *GateInput, _ map[string][]GateWindow, _ map[string]Train) { delete(in.Stamps, "b") }, false},
		{"previous train not bracketed", func(in *GateInput, _ map[string][]GateWindow, _ map[string]Train) {
			delete(in.Stamps["a"], Key{Code: "SMONT", Event: "D"})
		}, false},
		{"proposed gap too short", func(in *GateInput, _ map[string][]GateWindow, _ map[string]Train) {
			in.Stamps["b"][Key{Code: "SIDNY", Event: "D"}] = now - 150
		}, false},
		{"follower already observed past", func(in *GateInput, _ map[string][]GateWindow, _ map[string]Train) {
			in.Stamps["b"][Key{Code: "SMONT", Event: "A"}] = now - 5
		}, false},
		{"wrong reason", func(_ *GateInput, w map[string][]GateWindow, _ map[string]Train) {
			w[cx][0].Reason = gateReasonFullCycle
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := GateInput{Issue: now, Directions: map[string]string{"a": "S", "b": "N"},
				Stamps:    map[string]map[Key]float64{"a": {{Code: "SMONT", Event: "D"}: now - 161, {Code: "SIDNY", Event: "A"}: now - 100}, "b": {{Code: "SIDNY", Event: "D"}: now - 65}},
				Forecasts: map[string]map[Key]Estimate{"b": {{Code: "cx", Event: cx}: {now + 20}}}}
			raw := map[string][]GateWindow{cx: {{Start: now - 250, End: now + 45, IDs: []string{"a", "b"}, Unsupported: true, Reason: gateReasonRouteLocked}}}
			trains := map[string]Train{"a": {Kind: "DART"}, "b": {Kind: "DART"}}
			if tc.change != nil {
				tc.change(&in, raw, trains)
			}
			recoverMarkerFollower(in, raw, nil, trains)
			w := raw[cx][0]
			if tc.want {
				if w.Unsupported || w.Start != now-100 || w.End != now+45 || len(w.IDs) != 1 || w.IDs[0] != "b" {
					t.Fatalf("bad recovery %+v", w)
				}
			} else if !w.Unsupported {
				t.Fatalf("ineligible recovery %+v", w)
			}
		})
	}
}
