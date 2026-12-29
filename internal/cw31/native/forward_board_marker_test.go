package native

import (
	"crossingwatch/internal/cw31/trajectory"
	"fmt"
	"testing"
)

// A source clock advance accompanied by an explicit forward position is not
// evidence that the earlier station dwell continues. The alternate must be
// better supported by independent downstream board time, not just faster.
func TestForwardBoardFitUsesCorroboratedMarkerAndPreservesStock(t *testing.T) {
	const id = "E900|fixture"
	const n = 36000.0
	a := Anchor{Code: "LDWNE", Event: "A", Time: n - 150}
	seq := []string{"LDWNE", "SMONT", "SIDNY"}
	d := &Day{
		State: NewState(), Routes: map[string]Route{id: {Seq: seq}},
		names:                   map[string]string{"Road": "LDWNE", "Mount": "SMONT"},
		coordinateAnchorEnabled: map[string]bool{},
		forwardProbe:            true,
	}
	d.State.ActiveIDs = []string{id}
	d.State.Meta[id] = TrainMeta{Code: "E900", Direction: "S", Kind: "DART"}
	key := Key{Code: a.Code, Event: a.Event}
	d.State.Stamps[id] = map[Key][]Stamp{key: {{At: n - 140, Time: a.Time}}}
	d.same = &sameDay{
		ev:    map[string]map[Key][]Stamp{id: d.State.Stamps[id]},
		bound: map[string][]evidenceBound{id: {{n, Key{Code: "LDWNE", Event: "D"}, n - 18}}},
	}
	d.State.Boards = []BoardIssue{
		{At: n - 54, Rows: map[string]boardEvidence{id: {Latest: n - 60, LatestLocation: BoardObservation{n - 60, "Arrived Road"}}}},
		{At: n, Rows: map[string]boardEvidence{id: {Latest: n - 5, LatestLocation: BoardObservation{n - 5, "Departed Road"}}}},
	}
	var trips []*Trip
	for i := 0; i < 8; i++ {
		at := a.Time - float64(i+1)*86400
		departure, arrival := 85.0, 180.0
		if i >= 6 {
			departure, arrival = 130, 240
		}
		ev := map[Key]float64{
			key: at, {Code: "LDWNE", Event: "D"}: at + departure,
			{Code: "SMONT", Event: "A"}: at + arrival, {Code: "SMONT", Event: "D"}: at + arrival + 25,
			{Code: "SIDNY", Event: "A"}: at + arrival + 100, {Code: "SIDNY", Event: "D"}: at + arrival + 125,
		}
		trips = append(trips, trajectory.NewTrip(fmt.Sprintf("E%03d|synthetic", i), "S", "DART", seq, ev, nil))
	}
	d.forecaster = trajectory.NewForecaster(trips)
	setBoard := func(want float64) {
		x := boardAt(int64(n-5), "Departed Road")
		x.Seen = int64(n)
		x.Station = "SMONT"
		x.ExpectedArrival = int64(want)
		y := x
		y.Station = "LDWNE"
		y.ExpectedArrival = 0
		d.issueBoards = map[string][]Board{id: {x, y}}
	}
	marker := Key{Code: "SMONT", Event: "A"}
	before, _ := d.trainForecast(n, id, []Key{marker})
	if before[marker][0] != n+90 {
		t.Fatalf("stock marker fixture: %v", before)
	}
	raw, _ := d.trainForecast(n, id, nil)
	cross := Key{Code: "cx", Event: "serpentine"}
	if _, ok := raw[cross]; !ok {
		t.Fatalf("fixture has no crossing: %v", raw)
	}
	old := raw[cross]
	setBoard(n + 90)
	if fit := d.makeForwardBoardFit(n, map[string]map[Key]Estimate{id: raw}, map[string]float64{id: ST["LDWNE"]}, false); fit != nil {
		t.Fatal("independent board agrees with stock; should not retry")
	}
	setBoard(n + 30)
	fit := d.makeForwardBoardFit(n, map[string]map[Key]Estimate{id: raw}, map[string]float64{id: ST["LDWNE"]}, false)
	if fit == nil {
		t.Fatal("corroborated alternate not considered")
	}
	if raw[cross] != old || fit.estimates[id][cross][0] >= old[0] {
		t.Fatalf("stock mutated or alternate did not advance: %v %v", raw[cross], fit.estimates[id][cross])
	}
	if len(d.forwardClocks) != 0 || len(d.State.Stamps[id]) != 1 {
		t.Fatal("unaccepted trial changed clocks or actual stamps")
	}
	d.forwardClocks = fit.clocks
	got, _ := d.trainForecast(n, id, []Key{marker})
	if got[marker][0] != n+30 {
		t.Fatalf("alternate marker not corroborated: %v", got)
	}
}
