package native

import "testing"

func TestQueueTieTimetableProofAndVetoes(t *testing.T) {
	const a = "E001|fixture"
	const b = "E002|fixture"
	const n = 36000.0
	seq := []string{"CNLLY", "TARA", "PERSE", "GCDK", "LDWNE", "SMONT", "SIDNY", "BTSTN"}
	makeDay := func() (*Day, GateInput) {
		d := &Day{State: NewState(), Routes: map[string]Route{}, same: &sameDay{ev: map[string]map[Key][]Stamp{}}, issueBoards: map[string][]Board{}}
		d.State.Meta[a] = TrainMeta{Code: "E001", Direction: "S", Origin: "A"}
		d.State.Meta[b] = TrainMeta{Code: "E002", Direction: "S", Origin: "B"}
		for i, id := range []string{a, b} {
			d.Routes[id] = Route{Seq: seq, Schedule: map[string][2]float64{}}
			d.State.Schedule[id] = map[string][2]float64{}
			for j, c := range seq {
				v := n + float64(j*100+200-180*i)
				d.State.Schedule[id][c] = [2]float64{v, v}
			}
		}
		in := GateInput{Issue: n, Directions: map[string]string{a: "S", b: "S"}, Forecasts: map[string]map[Key]Estimate{a: {}, b: {}}}
		for i, c := range CrossingOrder {
			v := n + 600 + float64(i*100)
			in.Forecasts[a][Key{Code: "cx", Event: c}] = Estimate{v, v - 60, v + 60, 8}
			in.Forecasts[b][Key{Code: "cx", Event: c}] = Estimate{v + 20, v - 40, v + 80, 8}
		}
		return d, in
	}
	d, in := makeDay()
	if leader, ok := d.queueTimetableLeader(a, b, "lansdowne", "S", n); !ok || leader != b {
		t.Fatal("two shared live markers do not support schedule rank")
	}
	old := in.Forecasts[a][Key{Code: "cx", Event: "lansdowne"}]
	alt, rank, ok := d.queueTieAlternative(in)
	if !ok || rank.first != b || rank.second != a || alt.queueRank != (gateJoinPair{b, a}) {
		t.Fatalf("rank-only candidate: %+v %v", rank, ok)
	}
	if alt.Forecasts[a][Key{Code: "cx", Event: "lansdowne"}] != old || in.Forecasts[a][Key{Code: "cx", Event: "lansdowne"}] != old {
		t.Fatal("rank changed raw trajectory")
	}
	held := map[string]map[string]float64{"lansdowne": {a: old[0] + 100}}
	if cost := queueTieHoldCost(in, held); cost != 100 {
		t.Fatalf("hold cost %v", cost)
	}
	for _, tc := range []struct {
		name   string
		mutate func(*Day)
	}{
		{"actual movement", func(d *Day) {
			d.State.Stamps[a] = map[Key][]Stamp{{Code: "CNLLY", Event: "D"}: {{At: n - 1, Time: n - 20}}}
		}},
		{"same origin", func(d *Day) { m := d.State.Meta[b]; m.Origin = "A"; d.State.Meta[b] = m }},
		{"corridor anchor", func(d *Day) { d.same.ev[a] = map[Key][]Stamp{{Code: "CNLLY", Event: "D"}: {{At: n - 1, Time: n - 20}}} }},
		{"missing schedule", func(d *Day) { delete(d.State.Schedule, b) }},
		{"schedule rank unclear", func(d *Day) { d.State.Schedule[b]["GCDK"] = d.State.Schedule[a]["GCDK"] }},
		{"board contradicts", func(d *Day) {
			x := boardAt(int64(n-5), "")
			x.Seen = int64(n)
			x.Station = "LDWNE"
			x.ExpectedArrival = int64(n + 800)
			y := x
			y.ExpectedArrival = int64(n + 1000)
			d.issueBoards[a] = []Board{x}
			d.issueBoards[b] = []Board{y}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q, _ := makeDay()
			tc.mutate(q)
			if _, ok := q.queueTimetableLeader(a, b, "lansdowne", "S", n); ok {
				t.Fatal("unsupported order admitted")
			}
		})
	}
	// A documented same-service route timetable is allowed; missing
	// station values do not fall back to another service's history.
	d2, _ := makeDay()
	delete(d2.State.Schedule, a)
	r := d2.Routes[a]
	r.Schedule["CNLLY"] = [2]float64{100, 120}
	d2.Routes[a] = r
	d2.Zero = 35000
	if liveTimetable(d2, a, "CNLLY") != 35120 || liveTimetable(d2, a, "UNKNOWN") != 0 {
		t.Fatal("dated route timetable lookup")
	}
}
