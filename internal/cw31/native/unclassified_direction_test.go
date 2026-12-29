package native

import (
	"testing"
	"time"
)

func TestUnclassifiedDirectionNeedsUniqueIndependentProof(t *testing.T) {
	n := time.Date(2026, 12, 14, 11, 0, 0, 0, time.UTC).Unix()
	for _, tc := range []struct {
		name   string
		mutate func(*Train, *Engine)
		want   string
	}{
		{"board and scheduled route", func(*Train, *Engine) {}, "S"},
		{"board only no current status", func(x *Train, e *Engine) { x.CurrentStatus = ""; x.LastCurrent = 0 }, "S"},
		{"contradictory board", func(x *Train, e *Engine) { x.Boards[2].ExpectedArrival = n + 160 }, ""},
		{"no origin", func(x *Train, e *Engine) { x.Stops[0].Kind = "S" }, ""},
		{"no independent boards", func(x *Train, e *Engine) { x.Boards = nil }, ""},
		{"wrong existing identity untouched", func(x *Train, e *Engine) {
			e.day.State.Meta[x.ID] = TrainMeta{Code: x.Code, Origin: x.Origin, Destination: x.Destination, Direction: "N"}
		}, ""},
		{"cancelled", func(x *Train, e *Engine) { e.dropout.cancelled = map[string]int64{x.ID: n} }, ""},
		{"no exact service identity", func(x *Train, e *Engine) { x.ID = "unknown" }, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			x := scheduledProofFixture(n)
			x.ID = "E000|fixture"
			x.Direction = ""
			e := &Engine{day: &Day{State: NewState(), names: map[string]string{"Dublin Connolly": "CNLLY"}}}
			tc.mutate(&x, e)
			raw := Request{Epoch: n, Available: true, Trains: []Train{x}}
			next, proof := e.resolveUnclassifiedDirections(raw, nil)
			if raw.Trains[0].Direction != "" || next.Trains[0].Direction != tc.want || proof[x.ID] != tc.want {
				t.Fatalf("got %q proof %v want %q", next.Trains[0].Direction, proof, tc.want)
			}
		})
	}
}

func TestUnclassifiedBoardDirectionIndependentOfUncertainTravelGap(t *testing.T) {
	n := time.Date(2026, 12, 14, 11, 0, 0, 0, time.UTC).Unix()
	for _, tc := range []struct {
		name   string
		mutate func(*Train)
		want   bool
	}{
		{"three consistent sources", func(*Train) {}, true},
		{"coordinate disagrees", func(x *Train) { x.ReportedLat = 53.3206; x.ReportedLon = -6.21112 }, false},
		{"source clock a second in the future", func(x *Train) {
			for i := range x.Boards {
				x.Boards[i].SourceTime = "2026-12-14T11:00:01.100"
			}
		}, false},
		{"board contradicts current station", func(x *Train) { x.Boards[0].LastLocation = "Arrived Sydney Parade" }, false},
		{"actual direction conflicts", func(x *Train) { x.Stops[1].Arrival = n - 230; x.Stops[1].Departure = n - 229 }, false},
		{"no actual progress", func(x *Train) { x.Stops[0].Departure = 0; x.Stops[1].Arrival = 0; x.Stops[1].Departure = 0 }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			x := Train{ID: "E000|fixture", Code: "E000", Direction: "N", Kind: "DART", Origin: "Bray", Destination: "Howth", CurrentStatus: "R", LastCurrent: n, LastDetail: n, ReportedLat: 53.2991, ReportedLon: -6.1651}
			for i, code := range []string{"DLERY", "SHILL", "SEAPT", "BROCK", "BTSTN", "SIDNY", "SMONT", "LDWNE", "GCDK"} {
				a := n - 300 + int64(i*140)
				x.Stops = append(x.Stops, Stop{Code: code, Kind: "S", Order: i + 1, ScheduledA: a, ScheduledD: a + 20})
			}
			x.Stops[0].Departure = n - 210
			x.Stops[1].Arrival = n - 100
			x.Stops[1].Departure = n - 40
			x.Stops[2].Arrival = n - 20
			for _, code := range []string{"BTSTN", "SIDNY", "LDWNE"} {
				pos := 0
				for i, s := range x.Stops {
					if s.Code == code {
						pos = i
					}
				}
				x.Boards = append(x.Boards, Board{Station: code, Seen: n, SourceTime: "2026-12-14T11:00:00.125", LastLocation: "Arrived Seapoint", ExpectedArrival: x.Stops[pos].ScheduledA})
			}
			d := &Day{State: NewState(), names: map[string]string{"Seapoint": "SEAPT", "Sydney Parade": "SIDNY"}}
			tc.mutate(&x)
			if got := d.corroboratedUnclassifiedBoardDirection(x, Request{Epoch: n}); got != tc.want {
				t.Fatalf("got %v want %v", got, tc.want)
			}
		})
	}
}

func TestSharedBoardOnlyProofRepairsExplicitWrongDirection(t *testing.T) {
	n := time.Date(2026, 12, 14, 11, 0, 0, 0, time.UTC).Unix()
	for _, tc := range []struct {
		name             string
		known            bool
		raw, prior, want string
	}{
		{"first wrong raw direction", false, "N", "", "S"},
		{"wrong retained direction now corrected raw", true, "S", "N", "S"},
		{"two agreeing direction fields not reversed by boards", true, "N", "N", "N"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			x := scheduledProofFixture(n)
			x.ID = "E000|fixture"
			x.CurrentStatus = ""
			x.LastCurrent = 0
			x.Direction = tc.raw
			e := &Engine{day: &Day{State: NewState(), names: map[string]string{"Dublin Connolly": "CNLLY"}}}
			if tc.known {
				e.day.State.Meta[x.ID] = TrainMeta{Code: x.Code, Origin: x.Origin, Destination: x.Destination, Direction: tc.prior}
			}
			req := Request{Epoch: n, Available: true, Trains: []Train{x}}
			next, proof := e.correctInputDirections(req)
			if next.Trains[0].Direction != tc.want || req.Trains[0].Direction != tc.raw {
				t.Fatalf("got %q proof %v want %q", next.Trains[0].Direction, proof, tc.want)
			}
			if tc.known {
				e.repairConfirmedDirections(next)
				if e.day.State.Meta[x.ID].Direction != tc.want {
					t.Fatal("retained direction inconsistent")
				}
			}
		})
	}
}

func TestDirectionAtDocumentedEntryBeforeRunningStatus(t *testing.T) {
	n := time.Date(2026, 12, 14, 11, 0, 0, 0, time.UTC).Unix()
	for _, tc := range []struct {
		name   string
		mutate func(*Train)
		want   bool
	}{
		{"arrival and three ordered future boards", func(*Train) {}, true},
		{"not yet arrived", func(x *Train) { x.Stops[0].Arrival = 0 }, false},
		{"already departed", func(x *Train) { x.Stops[0].Departure = n - 10 }, false},
		{"no documented entry", func(x *Train) { x.Stops[0].Kind = "S" }, false},
		{"two boards", func(x *Train) { x.Boards = x.Boards[:2] }, false},
		{"board not coherent with timetable", func(x *Train) { x.Boards[0].ExpectedArrival += 180 }, false},
		{"conflicting board movement", func(x *Train) { x.Boards[0].LastLocation = "Departed Tara Street" }, false},
		{"opposite direction", func(x *Train) { x.Direction = "N" }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			x := scheduledProofFixture(n)
			x.ID = "E000|fixture"
			x.Origin = "Malahide"
			x.Stops[0].Arrival = n - 30
			x.Boards = nil
			for _, i := range []int{2, 4, 6} {
				s := x.Stops[i]
				x.Boards = append(x.Boards, Board{Station: s.Code, SourceTime: "2026-12-14T11:00:00.125", Seen: n, ExpectedArrival: s.ScheduledA})
			}
			e := &Engine{day: &Day{State: NewState(), names: map[string]string{"Malahide": "MHIDE"}}}
			tc.mutate(&x)
			if got := e.day.corroboratedRouteBoardDirection(x, Request{Epoch: n}, true); got != tc.want {
				t.Fatalf("got %v want %v", got, tc.want)
			}
		})
	}
}

func TestStaleRouteDirectionRequiresFreshCoherentBoardBatch(t *testing.T) {
	n := time.Date(2026, 12, 14, 11, 0, 0, 0, time.UTC).Unix()
	for _, tc := range []struct {
		name   string
		mutate func(*Train, *Day)
		want   bool
	}{
		{"stale exact service route and coherent boards", func(*Train, *Day) {}, true},
		{"unknown retained identity", func(x *Train, d *Day) { delete(d.State.Meta, x.ID) }, false},
		{"same retained direction", func(x *Train, d *Day) { m := d.State.Meta[x.ID]; m.Direction = x.Direction; d.State.Meta[x.ID] = m }, false},
		{"different endpoint", func(x *Train, d *Day) { m := d.State.Meta[x.ID]; m.Destination = "Dalkey"; d.State.Meta[x.ID] = m }, false},
		{"expired route detail", func(x *Train, _ *Day) { x.LastDetail = n - 601 }, false},
		{"future route detail", func(x *Train, _ *Day) { x.LastDetail = n + 1 }, false},
		{"mixed board receipt batch", func(x *Train, _ *Day) { x.Boards[0].Seen = n - 1; x.Boards[0].SourceTime = "2026-12-14T10:59:59.125" }, false},
		{"contradictory location", func(x *Train, _ *Day) { x.Boards[0].LastLocation = "Departed Tara Street" }, false},
		{"insufficient fresh boards", func(x *Train, _ *Day) { x.Boards = x.Boards[:2] }, false},
		{"prior actual progress", func(x *Train, d *Day) {
			d.State.Stamps[x.ID] = map[Key][]Stamp{{Code: "SMONT", Event: "D"}: {{At: float64(n - 30), Time: float64(n - 35)}}}
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			x := scheduledProofFixture(n)
			x.ID = "E000|fixture"
			x.Direction = "S"
			x.CurrentStatus = "R"
			x.LastCurrent = n - 480
			x.LastDetail = n - 570
			x.Boards = nil
			for _, i := range []int{2, 4, 6} {
				s := x.Stops[i]
				x.Boards = append(x.Boards, Board{Station: s.Code, SourceTime: "2026-12-14T11:00:00.125", Seen: n, ExpectedArrival: s.ScheduledA, LastLocation: "Arrived Howth Junction"})
			}
			d := &Day{State: NewState(), names: map[string]string{"Howth Junction": "HWTHJ"}}
			d.State.Meta[x.ID] = TrainMeta{Code: x.Code, Origin: x.Origin, Destination: x.Destination, Direction: "N"}
			tc.mutate(&x, d)
			if got := d.independentDirectionProof(x, Request{Epoch: n}); got != tc.want {
				t.Fatalf("got %v want %v", got, tc.want)
			}
		})
	}
}
