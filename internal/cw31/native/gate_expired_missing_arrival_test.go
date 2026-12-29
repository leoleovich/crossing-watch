package native

import (
	"testing"
	"time"
)

func TestExpiredMissingAdjacentArrivalRequiresIndependentProgression(t *testing.T) {
	const n = 1000.0
	const id = "E123|fixture"
	const cx = "serpentine"
	stamp := time.Unix(995, 0).UTC().Format("2006-01-02T15:04:05")
	for _, dn := range []string{"N", "S"} {
		t.Run(dn, func(t *testing.T) {
			trigger, before, after, beforeName, lat, lon := "SIDNY", "SMONT", "LDWNE", "Sandymount", 53.3281, -6.2212
			if dn == "S" {
				trigger, before, after, beforeName, lat, lon = "GCDK", "LDWNE", "SMONT", "Lansdowne Road", 53.3347, -6.2298
			}
			gateKey := Key{Code: "cx", Event: cx}
			triggerKey := Key{Code: trigger, Event: "D"}
			for _, tc := range []struct {
				name   string
				mutate func(*GateInput, *Train)
				want   bool
			}{
				{"consistent fresh board and coded position", nil, true},
				{"old actual trigger", func(in *GateInput, t *Train) { in.Stamps[id][triggerKey] = 600; t.LastEvent = 600 }, false},
				{"different last event", func(_ *GateInput, t *Train) { t.LastEvent = 799 }, false},
				{"different last location", func(_ *GateInput, t *Train) { t.LastLocation = after }, false},
				{"not departed", func(_ *GateInput, t *Train) { t.State = "arrived" }, false},
				{"not at adjacent station", func(_ *GateInput, t *Train) { t.ReportedLat = 0; t.ReportedLon = 0 }, false},
				{"contradictory board", func(_ *GateInput, t *Train) { t.Boards[1].LastLocation = "Arrived " + beforeName }, false},
				{"missing current board consensus", func(_ *GateInput, t *Train) { t.Boards = t.Boards[:1] }, false},
				{"stale board source", func(_ *GateInput, t *Train) {
					t.Boards[0].SourceTime = time.Unix(940, 0).UTC().Format("2006-01-02T15:04:05")
				}, false},
				{"observed downstream passage", func(in *GateInput, _ *Train) { in.Stamps[id][Key{Code: after, Event: "A"}] = 990 }, false},
				{"known adjacent departure", func(in *GateInput, _ *Train) { in.Stamps[id][Key{Code: before, Event: "D"}] = 980 }, false},
				{"still expired prediction", func(_ *GateInput, t *Train) { t.Boards[0].ExpectedArrival = 995 }, false},
			} {
				t.Run(tc.name, func(t *testing.T) {
					d := &Day{names: map[string]string{beforeName: before}}
					in := GateInput{Issue: n, Directions: map[string]string{id: dn}, Stamps: map[string]map[Key]float64{id: {triggerKey: 800}}, Forecasts: map[string]map[Key]Estimate{id: {gateKey: {945, 935, 960, 20}}},
						PredictEvent: func(_ string, k Key) (float64, bool) { return 965, k == (Key{Code: after, Event: "A"}) }}
					train := Train{ID: id, Code: "E123", Kind: "DART", Direction: dn, CurrentStatus: "R", State: "departed", LastLocation: trigger, LastEvent: 800, LastCurrent: 995, ReportedLat: lat, ReportedLon: lon,
						Boards: []Board{{Station: after, Seen: 995, SourceTime: stamp, LastLocation: "Departed " + beforeName, ExpectedArrival: 1030}, {Station: "PERSE", Seen: 995, SourceTime: stamp, LastLocation: "Departed " + beforeName, ExpectedArrival: 1120}}}
					if tc.mutate != nil {
						tc.mutate(&in, &train)
					}
					w := map[string][]GateWindow{cx: {{Start: 820, End: 965, IDs: []string{id}}}}
					d.State = NewState()
					d.State.Boards = []BoardIssue{
						{At: 950, Rows: map[string]boardEvidence{id: {LatestLocation: BoardObservation{SourceTime: 945, LastLocation: "Arrived " + beforeName}}}},
						{At: n, Rows: map[string]boardEvidence{id: {LatestLocation: BoardObservation{SourceTime: 995, LastLocation: "Departed " + beforeName}}}},
					}
					old := groupingHistory{issue: 950, evidence: map[string]map[Key]float64{id: {triggerKey: 800}},
						estimates: map[string]map[Key]Estimate{id: {gateKey: {995, 985, 1010, 20}}},
						windows:   map[string][]GateWindow{cx: {{Start: 820, End: 1015, IDs: []string{id}}}},
						trains:    map[string]groupingTrainEvidence{id: {state: "departed", location: trigger, lat: lat, lon: lon}},
					}
					got := d.expiredApproachCandidates(in, w, nil, map[string]Train{id: train}, int64(n), old)
					if !tc.want {
						if len(got) != 0 {
							t.Fatalf("ineligible correction %+v", got)
						}
						return
					}
					if len(got) != 1 || got[0].crossing != cx || got[0].eta != 995 || !got[0].pastOnly {
						t.Fatalf("unexpected correction %+v", got)
					}
					if in.Stamps[id][Key{Code: before, Event: "A"}] != 0 {
						t.Fatal("invented arrival")
					}
				})
			}
		})
	}
}

func TestExpiredMissingArrivalPriorMustBeDueAndUnchanged(t *testing.T) {
	const id = "E123|fixture"
	const cx = "serpentine"
	const n = 1000.0
	trigger := Key{Code: "SIDNY", Event: "D"}
	k := Key{Code: "cx", Event: cx}
	for _, tc := range []struct {
		name   string
		mutate func(*Day, *groupingHistory, *GateInput)
		want   bool
	}{
		{"due prior", nil, true},
		{"future prior", func(_ *Day, o *groupingHistory, _ *GateInput) { o.estimates[id][k] = Estimate{1001, 990, 1010, 10} }, false},
		{"expired prior", func(_ *Day, o *groupingHistory, _ *GateInput) { o.estimates[id][k] = Estimate{970, 960, 980, 10} }, false},
		{"held prior", func(_ *Day, o *groupingHistory, _ *GateInput) { o.holds = gateTimes{cx: {id: 995}} }, false},
		{"no prior active window", func(_ *Day, o *groupingHistory, _ *GateInput) { o.windows[cx][0].Start = 975 }, false},
		{"new actual stamp", func(_ *Day, _ *groupingHistory, i *GateInput) { i.Stamps[id][Key{Code: "SMONT", Event: "A"}] = 975 }, false},
		{"old board not adjacent arrival", func(d *Day, _ *groupingHistory, _ *GateInput) {
			d.State.Boards[0].Rows[id] = boardEvidence{LatestLocation: BoardObservation{SourceTime: 945, LastLocation: "Departed Sydney Parade"}}
		}, false},
		{"old board too old", func(d *Day, _ *groupingHistory, _ *GateInput) {
			d.State.Boards[0].Rows[id] = boardEvidence{LatestLocation: BoardObservation{SourceTime: 900, LastLocation: "Arrived Sandymount"}}
		}, false},
		{"duplicate departure state", func(d *Day, _ *groupingHistory, _ *GateInput) {
			d.State.Boards[0].Rows[id] = boardEvidence{LatestLocation: BoardObservation{SourceTime: 945, LastLocation: "Departed Sandymount"}}
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := &Day{names: map[string]string{"Sandymount": "SMONT"}, State: NewState()}
			d.State.Boards = []BoardIssue{{At: 950, Rows: map[string]boardEvidence{id: {LatestLocation: BoardObservation{SourceTime: 945, LastLocation: "Arrived Sandymount"}}}},
				{At: n, Rows: map[string]boardEvidence{id: {LatestLocation: BoardObservation{SourceTime: 995, LastLocation: "Departed Sandymount"}}}}}
			old := groupingHistory{issue: 950, evidence: map[string]map[Key]float64{id: {trigger: 800}}, estimates: map[string]map[Key]Estimate{id: {k: {995, 985, 1010, 20}}},
				windows: map[string][]GateWindow{cx: {{Start: 820, End: 1015, IDs: []string{id}}}}, trains: map[string]groupingTrainEvidence{id: {state: "departed", location: "SIDNY", lat: 53.3281, lon: -6.2212}}}
			in := GateInput{Issue: n, Stamps: map[string]map[Key]float64{id: {trigger: 800}}}
			if tc.mutate != nil {
				tc.mutate(d, &old, &in)
			}
			got, ok := d.expiredMissingArrivalMiddle(old, in, id, cx, "SMONT", trigger, 945, 1010, 20, 1000)
			if ok != tc.want || ok && got != 995 {
				t.Fatalf("got %v,%v", got, ok)
			}
		})
	}
}

func TestExpiredMissingRecoveryCannotShiftIndependentFutureWindow(t *testing.T) {
	const id = "E123|fixture"
	const other = "E456|fixture"
	const cx = "serpentine"
	k := Key{Code: "cx", Event: cx}
	before := GateInput{Issue: 1000, Directions: map[string]string{id: "N", other: "S"}, Forecasts: map[string]map[Key]Estimate{id: {k: {945, 935, 955, 10}}, other: {k: {1200, 1190, 1210, 10}}}}
	r := expiredApproach{id: id, crossing: cx, eta: 995, pastOnly: true}
	alternative := r.retry(before)
	old := map[string][]GateWindow{cx: {{Start: 1050, End: 1220, IDs: []string{other}}}}
	good := map[string][]GateWindow{cx: {{Start: 820, End: 1015, IDs: []string{id}}, {Start: 1050, End: 1220, IDs: []string{other}}}}
	if !r.preservesFuture(before, alternative, old, good, nil, nil, 1000, 0) {
		t.Fatal("valid independent active recovery rejected")
	}
	bad := map[string][]GateWindow{cx: {{Start: 820, End: 1015, IDs: []string{id}}, {Start: 1060, End: 1220, IDs: []string{other}}}}
	if r.preservesFuture(before, alternative, old, bad, nil, nil, 1000, 0) {
		t.Fatal("changed independent future onset")
	}
	if r.preservesFuture(before, alternative, old, good, nil, gateTimes{cx: {id: 1001}}, 1000, 0) {
		t.Fatal("invented future passage")
	}
}
