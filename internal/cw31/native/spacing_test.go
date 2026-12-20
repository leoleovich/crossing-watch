package native

import "testing"

// Two southbound trains last recorded arriving at Connolly have equal progress: one is a
// long-distance service waiting there for its timetable, the other a DART that has just
// arrived and leaves first. The same-direction spacing must not queue the DART behind the
// waiting train because its train ID sorts first (it once pushed real DARTs past the end of
// the chart), and the result must not depend on the order the trains arrive in.
func TestSpacingTieAtSameStationFollowsForecastsNotTrainIDs(t *testing.T) {
	e, err := NewEngine()
	if err != nil {
		t.Fatal(err)
	}
	probe, err := NewDay("2026-12-08", e.history)
	if err != nil {
		t.Fatal(err)
	}
	dart, long := probe.Routes["E241"], probe.Routes["A610"]
	if dart.Schedule["CNLLY"][0] == 0 || long.Schedule["CNLLY"][1] == 0 || dart.Schedule["LDWNE"][0] == 0 || long.Schedule["LDWNE"] == [2]float64{} {
		t.Skip("history routes for the fixture services are not available")
	}
	n := probe.Zero + dart.Schedule["CNLLY"][0] + 30
	stops := func(r Route, arrivedCNLLY float64) []Stop {
		var out []Stop
		for i, c := range r.Seq {
			if _, onCorridor := ST[c]; !onCorridor {
				continue
			}
			s := r.Schedule[c]
			st := Stop{Code: c, Order: i + 1, ScheduledA: int64(nonzeroAdd(s[0], probe.Zero)), ScheduledD: int64(nonzeroAdd(s[1], probe.Zero))}
			if c == "CNLLY" {
				st.Arrival = int64(arrivedCNLLY)
			}
			out = append(out, st)
		}
		return out
	}
	trains := []Train{
		{ID: "A610|08 Dec 2026", Code: "A610", Direction: "S", CurrentStatus: "R", Stops: stops(long, n-760)},
		{ID: "E241|08 Dec 2026", Code: "E241", Direction: "S", CurrentStatus: "R", Stops: stops(dart, n-30)},
	}
	lansdowne := Key{Code: "cx", Event: "lansdowne"}
	forecast := func(order []Train) map[string]map[Key]Estimate {
		d, err := NewDay("2026-12-08", e.history)
		if err != nil {
			t.Fatal(err)
		}
		if err := d.Ingest(n, order, nil, 0); err != nil {
			t.Fatal(err)
		}
		return d.IssueForecast(n)
	}
	a := forecast(trains)
	b := forecast([]Train{trains[1], trains[0]})
	qa, okA := a["E241|08 Dec 2026"][lansdowne]
	qb, okB := b["E241|08 Dec 2026"][lansdowne]
	ql, okL := a["A610|08 Dec 2026"][lansdowne]
	if !okA || !okB || !okL {
		t.Fatalf("missing Lansdowne forecasts: %v %v %v", qa, qb, ql)
	}
	if qa != qb {
		t.Fatalf("forecast depends on the input order: %v vs %v", qa, qb)
	}
	if qa[0] >= ql[0] {
		t.Fatalf("DART queued behind the waiting train: DART %v, waiting train %v (issue %v)", qa[0]-n, ql[0]-n, n)
	}
}
