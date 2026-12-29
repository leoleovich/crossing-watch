package native

import (
	"reflect"
	"testing"
)

func confirmedDirectionFixture(n int64) Train {
	return Train{ID: "synthetic", Code: "E000", Direction: "N", Kind: "DART", CurrentStatus: "R", LastCurrent: n, LastDetail: n, Stops: []Stop{
		{Code: "BTSTN", Kind: "S", Order: 1, Arrival: n - 125, Departure: n - 100, ScheduledA: n - 130, ScheduledD: n - 100},
		{Code: "SIDNY", Kind: "S", Order: 2, Arrival: n - 30, Departure: n - 5, ScheduledA: n - 40, ScheduledD: n - 10},
		{Code: "SMONT", Kind: "S", Order: 3, ScheduledA: n + 90, ScheduledD: n + 120},
		{Code: "LDWNE", Kind: "S", Order: 4, ScheduledA: n + 215, ScheduledD: n + 245},
	}}
}

func TestConfirmedFutureCrossingDirectionRejectsWeakEvidence(t *testing.T) {
	const n int64 = 10000
	for _, tc := range []struct {
		name   string
		change func(*Train)
		want   bool
	}{
		{"strong", func(*Train) {}, true},
		{"one actual station", func(x *Train) { x.Stops[1].Arrival = 0; x.Stops[1].Departure = 0 }, false},
		{"contradictory direction", func(x *Train) { x.Direction = "S" }, false},
		{"wrong event order", func(x *Train) { x.Stops[1].Arrival = n - 150; x.Stops[1].Departure = n - 140 }, false},
		{"physically impossible travel", func(x *Train) {
			x.Stops[0].Arrival = n - 15
			x.Stops[0].Departure = n - 10
			x.Stops[1].Arrival = n - 7
			x.Stops[1].Departure = n - 5
		}, false},
		{"same station order", func(x *Train) { x.Stops[1].Order = 1 }, false},
		{"future event stamp", func(x *Train) { x.Stops[1].Departure = n + 1 }, false},
		{"stale current", func(x *Train) { x.LastCurrent = n - 121 }, false},
		{"stale detail", func(x *Train) { x.LastDetail = n - 121 }, false},
		{"empty movement", func(x *Train) { x.MovementEmpty = true }, false},
		{"completed route", func(x *Train) { x.Stops = x.Stops[:2] }, false},
		{"not running", func(x *Train) { x.CurrentStatus = "N" }, false},
		{"no documented route", func(x *Train) { x.Stops[2].Kind = ""; x.Stops[3].Kind = "" }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			x := confirmedDirectionFixture(n)
			tc.change(&x)
			if got := confirmedFutureCrossingDirection(x, n, nil); got != tc.want {
				t.Fatalf("got %t want %t", got, tc.want)
			}
		})
	}
	// A commuter whose actual route terminates north of every crossing is
	// not an eligible road-crossing forecast just because direction is known.
	x := confirmedDirectionFixture(n)
	x.Direction = "S"
	x.Stops = []Stop{
		{Code: "CNLLY", Kind: "S", Order: 1, Departure: n - 100},
		{Code: "TARA", Kind: "S", Order: 2, Arrival: n - 30, Departure: n - 5},
		{Code: "GCDK", Kind: "S", Order: 3, ScheduledA: n + 90, ScheduledD: n + 120},
	}
	if confirmedFutureCrossingDirection(x, n, nil) {
		t.Fatal("unrelated commuter was admitted")
	}
}

func TestRepairConfirmedDirectionInvalidatesOnlyAffectedPriors(t *testing.T) {
	const n int64 = 10000
	x := confirmedDirectionFixture(n)
	id, other := x.ID, "other"
	s := NewState()
	s.Meta[id] = TrainMeta{Code: x.Code, Direction: "S", Kind: "DART"}
	s.Meta[other] = TrainMeta{Direction: "N"}
	stamps := map[Key][]Stamp{{Code: "BTSTN", Event: "D"}: {{At: float64(n - 45), Time: float64(n - 100)}}}
	s.Stamps[id] = stamps
	e := &Engine{day: &Day{State: s, lastEntries: map[string]entryEst{id: {}, other: {}}, nearExitPrior: map[string]nearExitEstimate{id: {}, other: {}}},
		dropout:       dropoutState{tracks: map[string]dropoutTrack{id: {}, other: {}}},
		closingPrior:  map[string]closingHistory{"serpentine": {windows: map[string]lastClosing{id: {}, other: {}, closingMembers([]string{id, other}): {}}}},
		groupingPrior: groupingHistory{windows: map[string][]GateWindow{"serpentine": {{IDs: []string{id, other}}, {IDs: []string{other}}}}, estimates: map[string]map[Key]Estimate{id: {}, other: {}}, holds: gateTimes{"serpentine": {id: 1, other: 2}}, evidence: map[string]map[Key]float64{id: {}, other: {}}, trains: map[string]groupingTrainEvidence{id: {}, other: {}}},
		narrowPrior:   narrowHistory{decision: map[string]map[gateJoinPair]narrowDecision{"serpentine": {{first: id, opposite: other}: narrowJoin, {first: "unrelated", opposite: other}: narrowJoin}}, joined: map[string]map[gateJoinPair]bool{"serpentine": {{first: id, opposite: other}: true, {first: "unrelated", opposite: other}: true}}},
	}
	if got := e.repairConfirmedDirections(Request{Epoch: n, Available: true, Trains: []Train{x}}); got != 1 {
		t.Fatalf("repaired %d", got)
	}
	if s.Meta[id].Direction != "N" || s.Meta[other].Direction != "N" || !reflect.DeepEqual(s.Stamps[id], stamps) {
		t.Fatal("movement or unrelated metadata changed")
	}
	if len(e.dropout.tracks) != 1 || len(e.day.lastEntries) != 1 || len(e.day.nearExitPrior) != 1 || len(e.closingPrior["serpentine"].windows) != 1 || len(e.groupingPrior.windows["serpentine"]) != 1 || len(e.groupingPrior.estimates) != 1 || len(e.groupingPrior.holds["serpentine"]) != 1 || len(e.narrowPrior.decision["serpentine"]) != 1 || len(e.narrowPrior.joined["serpentine"]) != 1 {
		t.Fatal("incorrect prior retirement")
	}
	if got := e.repairConfirmedDirections(Request{Epoch: n + 1, Available: true, Trains: []Train{x}}); got != 0 {
		t.Fatal("repeated same direction correction")
	}
	s.Meta[id] = TrainMeta{Direction: "S"}
	s.Boards = []BoardIssue{{At: float64(n + 10)}}
	if got := e.repairConfirmedDirections(Request{Epoch: n, Available: true, Trains: []Train{x}}); got != 0 || s.Meta[id].Direction != "S" {
		t.Fatal("stale request changed direction")
	}
}
