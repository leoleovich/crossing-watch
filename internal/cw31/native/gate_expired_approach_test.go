package native

import (
	"testing"
	"time"
)

func TestExpiredApproachUsesFreshCorroboratedNextStationBoard(t *testing.T) {
	const n = 1000.0
	const id = "E123|synthetic"
	const cx = "serpentine"
	k := Key{Code: "cx", Event: cx}
	stamp := time.Unix(995, 0).UTC().Format("2006-01-02T15:04:05")
	for _, tc := range []struct {
		name   string
		mutate func(*GateInput, map[string][]GateWindow, map[string]Train)
		want   bool
	}{
		{"expired estimate, next station future", nil, true},
		{"already active", func(_ *GateInput, w map[string][]GateWindow, _ map[string]Train) { w[cx][0].End = n + 20 }, false},
		{"actual adjacent departure known", func(in *GateInput, _ map[string][]GateWindow, _ map[string]Train) {
			in.Stamps[id][Key{Code: "LDWNE", Event: "D"}] = n - 70
		}, false},
		{"actual downstream arrival known", func(in *GateInput, _ map[string][]GateWindow, _ map[string]Train) {
			in.Stamps[id][Key{Code: "SMONT", Event: "A"}] = n - 5
		}, false},
		{"no actual arrival", func(in *GateInput, _ map[string][]GateWindow, _ map[string]Train) {
			delete(in.Stamps[id], Key{Code: "LDWNE", Event: "A"})
		}, false},
		{"position has advanced", func(_ *GateInput, _ map[string][]GateWindow, ts map[string]Train) {
			x := ts[id]
			x.ReportedLat = 53.3281
			x.ReportedLon = -6.2212
			ts[id] = x
		}, false},
		{"stale current position", func(_ *GateInput, _ map[string][]GateWindow, ts map[string]Train) {
			x := ts[id]
			x.LastCurrent = 900
			ts[id] = x
		}, false},
		{"board disagrees", func(_ *GateInput, _ map[string][]GateWindow, ts map[string]Train) {
			x := ts[id]
			x.Boards[1].LastLocation = "Arrived Lansdowne Road"
			ts[id] = x
		}, false},
		{"station forecast would still expire", func(_ *GateInput, _ map[string][]GateWindow, ts map[string]Train) {
			x := ts[id]
			x.Boards[0].ExpectedArrival = 990
			ts[id] = x
		}, false},
		{"next station board already past", func(in *GateInput, _ map[string][]GateWindow, ts map[string]Train) {
			x := ts[id]
			x.Boards[0].ExpectedArrival = 998
			ts[id] = x
			in.PredictEvent = func(_ string, k Key) (float64, bool) { return n - 50, k == (Key{Code: "SMONT", Event: "A"}) }
		}, false},
		{"no independent downstream estimate", func(in *GateInput, _ map[string][]GateWindow, _ map[string]Train) { in.PredictEvent = nil }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := &Day{names: map[string]string{"Lansdowne Road": "LDWNE"}}
			in := GateInput{Issue: n, Directions: map[string]string{id: "S"},
				Stamps:       map[string]map[Key]float64{id: {{Code: "GCDK", Event: "D"}: n - 200, {Code: "LDWNE", Event: "A"}: n - 120}},
				Forecasts:    map[string]map[Key]Estimate{id: {k: {n - 55, n - 65, n - 40, 20}, {Code: "cx", Event: "sandymount"}: {n + 25, n + 15, n + 45, 20}}},
				PredictEvent: func(_ string, k Key) (float64, bool) { return n - 35, k == (Key{Code: "SMONT", Event: "A"}) }}
			ts := map[string]Train{id: {ID: id, Code: "E123", Kind: "DART", Direction: "S", CurrentStatus: "R", LastCurrent: 995, ReportedLat: 53.3347, ReportedLon: -6.2298,
				Boards: []Board{{Station: "SMONT", Seen: 995, SourceTime: stamp, LastLocation: "Departed Lansdowne Road", ExpectedArrival: 1030}, {Station: "SIDNY", Seen: 995, SourceTime: stamp, LastLocation: "Departed Lansdowne Road", ExpectedArrival: 1120}}}}
			w := map[string][]GateWindow{cx: {{Start: n - 180, End: n - 34.9, IDs: []string{id}}}}
			if tc.mutate != nil {
				tc.mutate(&in, w, ts)
			}
			got := d.expiredApproachCandidates(in, w, nil, ts, int64(n))
			if !tc.want {
				if len(got) != 0 {
					t.Fatalf("ineligible correction %+v", got)
				}
				return
			}
			if len(got) != 1 || got[0].crossing != cx || got[0].eta != 1010 {
				t.Fatalf("unexpected correction %+v", got)
			}
			alt := got[0].retry(in)
			if alt.Forecasts[id][k][0] != 1010 || in.Forecasts[id][k][0] != 945 ||
				alt.Forecasts[id][Key{Code: "cx", Event: "sandymount"}] != in.Forecasts[id][Key{Code: "cx", Event: "sandymount"}] {
				t.Fatal("retry changed original or unrelated crossing estimate")
			}
		})
	}
}
