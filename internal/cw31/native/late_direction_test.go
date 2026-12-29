package native

import (
	"testing"
	"time"
)

func TestCorroboratedDirectionRequiresFreshConsistentMovement(t *testing.T) {
	const n int64 = 1000
	tr := Train{Direction: "N", CurrentStatus: "R", LastCurrent: n, LastDetail: n, Stops: []Stop{
		{Code: "BTSTN", Kind: "S", Departure: 800}, {Code: "SIDNY", Kind: "S", Arrival: 920, Departure: 940}}}
	if !corroboratedDirection(tr, n) {
		t.Fatal("valid ordered movement rejected")
	}
	south := tr
	south.Direction = "S"
	south.Stops = []Stop{{Code: "GCDK", Kind: "S", Departure: 800}, {Code: "LDWNE", Kind: "S", Arrival: 920, Departure: 940}}
	if !corroboratedDirection(south, n) {
		t.Fatal("valid southbound ordered movement rejected")
	}

	tests := []struct {
		name   string
		modify func(*Train)
	}{
		{"opposite", func(q *Train) { q.Direction = "S" }},
		{"missing", func(q *Train) { q.Direction = "" }},
		{"stale detail", func(q *Train) { q.LastDetail = n - 121 }},
		{"stale current", func(q *Train) { q.LastCurrent = n - 91 }},
		{"one station", func(q *Train) { q.Stops = q.Stops[1:] }},
		{"future event", func(q *Train) { q.Stops[0].Departure = n + 1 }},
		{"undocumented type", func(q *Train) { q.Stops[0].Kind = "C" }},
		{"contradictory sequence", func(q *Train) { q.Stops = append(q.Stops, Stop{Code: "BTSTN", Kind: "S", Arrival: 980}) }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			q := tr
			q.Stops = append([]Stop(nil), tr.Stops...)
			test.modify(&q)
			if corroboratedDirection(q, n) {
				t.Fatal("unproven direction accepted")
			}
		})
	}
}

func TestCorroboratedScheduledDirectionRequiresSameOrderedRoute(t *testing.T) {
	const n int64 = 1000
	old := TrainMeta{Code: "E000", Origin: "Bray", Destination: "Howth"}
	tr := Train{Code: "E000", Direction: "N", Origin: "Bray", Destination: "Howth", CurrentStatus: "N", LastDetail: n, LastCurrent: n, Stops: []Stop{
		{Code: "BTSTN", Kind: "S", Order: 1, ScheduledA: 1100, ScheduledD: 1130},
		{Code: "SIDNY", Kind: "S", Order: 2, ScheduledA: 1250, ScheduledD: 1280},
		{Code: "SMONT", Kind: "S", Order: 3, ScheduledA: 1370, ScheduledD: 1400},
	}}
	if !corroboratedScheduledDirection(old, tr, n) {
		t.Fatal("valid northbound route rejected")
	}
	south := tr
	south.Direction = "S"
	south.Stops = []Stop{
		{Code: "GCDK", Kind: "S", Order: 1, ScheduledA: 1100, ScheduledD: 1130},
		{Code: "LDWNE", Kind: "S", Order: 2, ScheduledA: 1250, ScheduledD: 1280},
		{Code: "SMONT", Kind: "S", Order: 3, ScheduledA: 1370, ScheduledD: 1400},
	}
	if !corroboratedScheduledDirection(old, south, n) {
		t.Fatal("valid southbound route rejected")
	}
	tests := []struct {
		name   string
		change func(*Train)
	}{
		{"wrong provider direction", func(q *Train) { q.Direction = "S" }},
		{"origin conflict", func(q *Train) { q.Origin = "Dublin Connolly" }},
		{"missing destination", func(q *Train) { q.Destination = "" }},
		{"stale detail", func(q *Train) { q.LastDetail = n - 121 }},
		{"duplicate station", func(q *Train) { q.Stops[1].Code = q.Stops[0].Code }},
		{"duplicate order", func(q *Train) { q.Stops[1].Order = q.Stops[0].Order }},
		{"wrong time order", func(q *Train) { q.Stops[1].ScheduledA = 1050 }},
		{"undocumented C", func(q *Train) { q.Stops[0].Kind = "C" }},
		{"no crossing", func(q *Train) { q.Stops[0].Code = "GCDK"; q.Stops[1].Code = "PERSE"; q.Stops[2].Code = "TARA" }},
		{"already past", func(q *Train) {
			for i := range q.Stops {
				q.Stops[i].ScheduledA -= 500
				q.Stops[i].ScheduledD -= 500
			}
		}},
		{"backwards actual", func(q *Train) { q.Stops[0].Arrival = 950; q.Stops[1].Arrival = 900 }},
		{"future actual stamp", func(q *Train) { q.Stops[0].Arrival = n + 5 }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			q := tr
			q.Stops = append([]Stop(nil), tr.Stops...)
			test.change(&q)
			if corroboratedScheduledDirection(old, q, n) {
				t.Fatal("unproven scheduled direction accepted")
			}
		})
	}
}

func TestResolveMissingCurrentDirectionsRequiresKnownSameService(t *testing.T) {
	const n int64 = 1000
	const id = "E000|fixture"
	d := &Day{State: NewState()}
	d.State.Meta[id] = TrainMeta{Code: "E000", Direction: "N", Origin: "Bray", Destination: "Howth"}
	tr := Train{ID: id, Code: "E000", Origin: "Bray", Destination: "Howth", CurrentStatus: "N", LastDetail: n, LastCurrent: n, Stops: []Stop{
		{Code: "BTSTN", Kind: "S", Order: 1, ScheduledA: 1100, ScheduledD: 1130},
		{Code: "SIDNY", Kind: "S", Order: 2, ScheduledA: 1250, ScheduledD: 1280},
		{Code: "SMONT", Kind: "S", Order: 3, ScheduledA: 1370, ScheduledD: 1400},
	}}
	req := Request{Epoch: n, Available: true, Trains: []Train{tr}}
	got, proof := d.resolveMissingCurrentDirections(req)
	if len(proof) != 1 || proof[id] != "N" || got.Trains[0].Direction != "N" || req.Trains[0].Direction != "" {
		t.Fatal("failed to restore direction on copy")
	}
	for _, test := range []struct {
		name   string
		change func(*Train)
	}{
		{"new identity", func(q *Train) { q.ID = "E000|other" }},
		{"wrong code", func(q *Train) { q.Code = "E001" }},
		{"explicit direction not overwritten", func(q *Train) { q.Direction = "S" }},
		{"route changed", func(q *Train) { q.Destination = "Dublin Connolly" }},
		{"stale detail", func(q *Train) { q.LastDetail = n - 121 }},
		{"unproven one stop", func(q *Train) { q.Stops = q.Stops[:1] }},
	} {
		t.Run(test.name, func(t *testing.T) {
			q := tr
			q.Stops = append([]Stop(nil), tr.Stops...)
			test.change(&q)
			x, p := d.resolveMissingCurrentDirections(Request{Epoch: n, Available: true, Trains: []Train{q}})
			if len(p) != 0 || x.Trains[0].Direction != q.Direction {
				t.Fatal("unproven or explicit field replaced")
			}
		})
	}
}

func TestMissingDirectionBoardProofUsesCurrentIndependentSources(t *testing.T) {
	const n int64 = 1000
	const id = "E000|fixture"
	old := TrainMeta{Code: "E000", Direction: "N", Origin: "Bray", Destination: "Howth"}
	d := &Day{State: NewState(), Routes: map[string]Route{"E000": {Seq: []string{"BTSTN", "SIDNY", "SMONT", "LDWNE", "GCDK"}}}, names: map[string]string{"Sydney Parade": "SIDNY"}}
	d.State.Meta[id] = old
	b1, b2 := boardAt(n-10, "Departed Sydney Parade"), boardAt(n-10, "Departed Sydney Parade")
	b1.Station, b1.Seen, b1.ExpectedArrival = "SMONT", n-5, n+80
	b2.Station, b2.Seen, b2.ExpectedArrival = "GCDK", n-5, n+240
	tr := Train{ID: id, Code: "E000", Direction: "N", Kind: "DART", Origin: "Bray", Destination: "Howth", CurrentStatus: "R", LastCurrent: n - 5, ReportedLat: 53.3206, ReportedLon: -6.21112, Boards: []Board{b1, b2}}
	if !d.corroboratedMissingDirectionBoards(old, tr, n, 0) {
		t.Fatal("valid independent board and coordinate proof rejected")
	}
	for _, test := range []struct {
		name   string
		change func(*Train)
	}{
		{"one board", func(q *Train) { q.Boards = q.Boards[:1] }},
		{"coordinate mismatch", func(q *Train) { q.ReportedLat = 53.3347; q.ReportedLon = -6.2298 }},
		{"stale current", func(q *Train) { q.LastCurrent = n - 61 }},
		{"phase disagreement", func(q *Train) { q.Boards[1].LastLocation = "Arrived Sydney Parade" }},
		{"time reversal", func(q *Train) { q.Boards[1].ExpectedArrival = n + 40 }},
		{"duplicate station", func(q *Train) { q.Boards[1].Station = q.Boards[0].Station }},
		{"unverified class", func(q *Train) { q.Kind = "Train" }},
	} {
		t.Run(test.name, func(t *testing.T) {
			q := tr
			q.Boards = append([]Board(nil), tr.Boards...)
			test.change(&q)
			if d.corroboratedMissingDirectionBoards(old, q, n, 0) {
				t.Fatal("unproven board direction accepted")
			}
		})
	}
}

func TestDirectionalProofRouteCollapsesOnlyAdjacentIdenticalStation(t *testing.T) {
	got := directionalProofRoute([]string{"TARA", "PERSE", "PERSE", "GCDK", "LDWNE", "SMONT"}, "S")
	if len(got) != 5 || got[1] != "PERSE" {
		t.Fatalf("invalid geometry-only route %+v", got)
	}
	if directionalProofRoute([]string{"TARA", "PERSE", "GCDK", "PERSE", "LDWNE"}, "S") != nil {
		t.Fatal("route revisit accepted")
	}
	if directionalProofRoute([]string{"TARA", "LDWNE", "GCDK", "SMONT"}, "S") != nil {
		t.Fatal("reversed route accepted")
	}
}

func TestEstablishedDirectionAllowsTwoPollIdentityProof(t *testing.T) {
	const n int64 = 1000
	const id = "E000|fixture"
	old := TrainMeta{Code: "E000", Direction: "N", Origin: "Bray", Destination: "Howth"}
	d := &Day{State: NewState()}
	d.State.Meta[id] = old
	tr := Train{ID: id, Code: "E000", Direction: "N", Origin: "Bray", Destination: "Howth", CurrentStatus: "N", LastDetail: n - 115, LastCurrent: n - 115, Stops: []Stop{
		{Code: "BTSTN", Kind: "S", Order: 1, ScheduledA: 1100, ScheduledD: 1130},
		{Code: "SIDNY", Kind: "S", Order: 2, ScheduledA: 1250, ScheduledD: 1280},
		{Code: "SMONT", Kind: "S", Order: 3, ScheduledA: 1370, ScheduledD: 1400},
	}}
	if corroboratedScheduledDirection(old, tr, n) {
		t.Fatal("new-direction proof improperly broadened")
	}
	tr.Direction = ""
	q, p := d.resolveMissingCurrentDirections(Request{Epoch: n, Available: true, Trains: []Train{tr}})
	if p[id] != "N" || q.Trains[0].Direction != "N" {
		t.Fatal("two-poll established identity proof rejected")
	}
	tr.LastCurrent = n - 121
	q, p = d.resolveMissingCurrentDirections(Request{Epoch: n, Available: true, Trains: []Train{tr}})
	if len(p) != 0 || q.Trains[0].Direction != "" {
		t.Fatal("expired identity proof accepted")
	}
}

func TestRetainKnownIdentityWithFreshPositionAndBoundedTimetable(t *testing.T) {
	n := time.Date(2026, 12, 14, 11, 0, 0, 0, time.UTC).Unix()
	for _, tc := range []struct {
		name   string
		mutate func(*Train)
		want   bool
	}{
		{"fresh running row with 136s old timetable", func(*Train) {}, true},
		{"expired timetable", func(x *Train) { x.LastDetail = n - 181 }, false},
		{"absent position", func(x *Train) { x.ReportedLat = 0 }, false},
		{"contradictory endpoint", func(x *Train) { x.Destination = "Howth" }, false},
		{"not running", func(x *Train) { x.CurrentStatus = "N" }, false},
		{"stale current", func(x *Train) { x.LastCurrent = n - 301 }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			x := scheduledProofFixture(n)
			x.ID = "E000|fixture"
			x.CurrentStatus = "R"
			x.LastDetail = n - 136
			x.ReportedLat = 53.4
			x.ReportedLon = -6.1
			// Only the route timetable supplies direction proof.
			x.Boards = nil
			d := &Day{State: NewState()}
			d.State.Meta[x.ID] = TrainMeta{Code: x.Code, Origin: x.Origin, Destination: x.Destination, Direction: x.Direction}
			x.Direction = ""
			tc.mutate(&x)
			q, proof := d.resolveMissingCurrentDirections(Request{Epoch: n, Available: true, Trains: []Train{x}})
			if (q.Trains[0].Direction == "S") != tc.want || (len(proof) > 0) != tc.want {
				t.Fatalf("got %q proof %v want %v", q.Trains[0].Direction, proof, tc.want)
			}
		})
	}
}
