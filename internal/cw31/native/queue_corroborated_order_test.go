package native

import "testing"

func TestCorroboratedOrderRequiresPositiveMixedRouteEvidence(t *testing.T) {
	const a = "E001|fixture"
	const b = "A001|fixture"
	const n = 36000.0
	makeDay := func() (*Day, GateInput, map[string][]GateWindow) {
		d := &Day{State: NewState(), Routes: map[string]Route{}, same: &sameDay{ev: map[string]map[Key][]Stamp{}}, issueBoards: map[string][]Board{}}
		seq := []string{"CNLLY", "TARA", "PERSE", "GCDK", "LDWNE", "SMONT", "SIDNY", "BTSTN"}
		in := GateInput{Issue: n, Directions: map[string]string{a: "S", b: "S"}, Forecasts: map[string]map[Key]Estimate{a: {}, b: {}}}
		for i, id := range []string{a, b} {
			d.State.Meta[id] = TrainMeta{Code: serviceCode(id), Direction: "S", Origin: id}
			d.Routes[id] = Route{Seq: seq, Schedule: map[string][2]float64{}}
			d.State.Schedule[id] = map[string][2]float64{}
			for j, c := range seq {
				v := n + float64(j*100+200-180*i)
				d.State.Schedule[id][c] = [2]float64{v, v}
			}
			row := boardAt(int64(n-5), "")
			row.Seen = int64(n)
			row.Station = "LDWNE"
			row.ExpectedArrival = int64(n + 800 - float64(i*180))
			d.issueBoards[id] = []Board{row}
		}
		w := map[string][]GateWindow{}
		for i, c := range CrossingOrder {
			v := n + 600 + float64(i*100)
			x, y := v, v-20
			if i == 0 {
				y = v + 20
			}
			in.Forecasts[a][Key{Code: "cx", Event: c}] = Estimate{x, x - 60, x + 60, 8}
			in.Forecasts[b][Key{Code: "cx", Event: c}] = Estimate{y, y - 60, y + 60, 8}
			w[c] = []GateWindow{{Start: x - 140, End: x + 20, IDs: []string{a}}, {Start: y - 140, End: y + 20, IDs: []string{b}}}
		}
		return d, in, w
	}
	d, in, w := makeDay()
	alt, tie, ok := d.corroboratedQueueAlternative(in, w, nil)
	if !ok || tie.first != b || tie.second != a || tie.crossing != "lansdowne" || alt.queueRank != (gateJoinPair{b, a}) {
		t.Fatalf("expected board and timetable corroborated rank: %+v %v", tie, ok)
	}
	for _, tc := range []struct {
		name   string
		mutate func(*Day, *GateInput, map[string][]GateWindow)
	}{
		{"no boards", func(d *Day, in *GateInput, w map[string][]GateWindow) { delete(d.issueBoards, b) }},
		{"contradictory board", func(d *Day, in *GateInput, w map[string][]GateWindow) {
			d.issueBoards[b][0].ExpectedArrival = int64(n + 1000)
		}},
		{"old board", func(d *Day, in *GateInput, w map[string][]GateWindow) { d.issueBoards[b][0].Seen = int64(n - 300) }},
		{"retained actual", func(d *Day, in *GateInput, w map[string][]GateWindow) {
			d.State.Stamps[b] = map[Key][]Stamp{{Code: "CNLLY", Event: "D"}: {{At: n - 1, Time: n - 20}}}
		}},
		{"corridor anchor", func(d *Day, in *GateInput, w map[string][]GateWindow) {
			d.same.ev[b] = map[Key][]Stamp{{Code: "CNLLY", Event: "D"}: {{At: n - 1, Time: n - 20}}}
		}},
		{"no projected inversion", func(d *Day, in *GateInput, w map[string][]GateWindow) {
			for _, c := range CrossingOrder {
				q := in.Forecasts[b][Key{Code: "cx", Event: c}]
				q[0] = in.Forecasts[a][Key{Code: "cx", Event: c}][0] + 20
				in.Forecasts[b][Key{Code: "cx", Event: c}] = q
			}
		}},
		{"intervening same direction", func(d *Day, in *GateInput, w map[string][]GateWindow) {
			id := "E002|fixture"
			in.Directions[id] = "S"
			in.Forecasts[id] = map[Key]Estimate{{Code: "cx", Event: "lansdowne"}: {n + 610, n + 550, n + 670, 8}}
		}},
		{"unsupported earlier cycle", func(d *Day, in *GateInput, w map[string][]GateWindow) { w["lansdowne"][0].Unsupported = true }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q, z, v := makeDay()
			tc.mutate(q, &z, v)
			if _, _, ok := q.corroboratedQueueAlternative(z, v, nil); ok {
				t.Fatal("unqualified correction")
			}
		})
	}
	held := newGateTimes()
	held["lansdowne"][a] = n + 700
	if !corroboratedOrderRepaired(in, w, w, nil, held, tie) {
		t.Fatal("consistent route should qualify")
	}
	held["serpentine"][b] = n + 760
	if corroboratedOrderRepaired(in, w, w, nil, held, tie) {
		t.Fatal("wrong downstream order must not qualify")
	}
}
