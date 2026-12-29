package native

import (
	"testing"
	"time"
)

func scheduledProofFixture(n int64) Train {
	x := Train{ID: "synthetic", Code: "E000", Direction: "S", Kind: "DART", CurrentStatus: "N", LastDetail: n, LastCurrent: n, Origin: "Dublin Connolly", Destination: "Bray"}
	for i, code := range []string{"CNLLY", "TARA", "PERSE", "GCDK", "LDWNE", "SMONT", "SIDNY"} {
		a := n + 120 + int64(i*125)
		kind := "S"
		if i == 0 {
			kind = "O"
		}
		x.Stops = append(x.Stops, Stop{Code: code, Kind: kind, Order: i + 1, ScheduledA: a, ScheduledD: a + 30})
		if i == 0 || i == 3 || i == 5 {
			x.Boards = append(x.Boards, Board{Station: code, SourceTime: "2026-12-14T11:00:00", Seen: n, ExpectedArrival: a, ExpectedDeparture: a + 30})
		}
	}
	return x
}
func TestScheduledDirectionProof(t *testing.T) {
	n := time.Date(2026, 12, 14, 11, 0, 0, 0, time.UTC).Unix()
	for _, tc := range []struct {
		name   string
		change func(*Train, *Day)
		want   bool
	}{
		{"origin and two boards", func(*Train, *Day) {}, true},
		{"only one downstream board", func(x *Train, d *Day) { x.Boards = x.Boards[:2] }, false},
		{"origin board missing", func(x *Train, d *Day) { x.Boards = x.Boards[1:] }, false},
		{"not documented origin", func(x *Train, d *Day) { x.Stops[0].Kind = "S" }, false},
		{"conflicting origin metadata", func(x *Train, d *Day) { x.Origin = "Dublin Pearse" }, false},
		{"origin clock far from schedule", func(x *Train, d *Day) { x.Boards[0].ExpectedDeparture += 180 }, false},
		{"origin departure overdue", func(x *Train, d *Day) { x.Stops[0].ScheduledA = n - 1; x.Stops[0].ScheduledD = n - 1 }, false},
		{"origin board stale", func(x *Train, d *Day) { x.Boards[0].Seen = n - 100 }, false},
		{"reported movement", func(x *Train, d *Day) { x.Boards[1].LastLocation = "Departed Connolly" }, false},
		{"actual departure", func(x *Train, d *Day) { x.Stops[0].Departure = n - 5 }, false},
		{"stored actual movement", func(x *Train, d *Day) {
			d.State.Stamps[x.ID] = map[Key][]Stamp{{Code: "CNLLY", Event: "D"}: {{At: float64(n - 5), Time: float64(n - 10)}}}
		}, false},
		{"running", func(x *Train, d *Day) { x.CurrentStatus = "R" }, false},
		{"stale detail", func(x *Train, d *Day) { x.LastDetail = n - 121 }, false},
		{"same station duplicate", func(x *Train, d *Day) { x.Boards = append(x.Boards, x.Boards[1]) }, false},
		{"downstream board contradicts route", func(x *Train, d *Day) { x.Boards[2].ExpectedArrival = n + 160 }, false},
		{"wrong direction", func(x *Train, d *Day) { x.Direction = "N" }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			x := scheduledProofFixture(n)
			d := &Day{State: NewState(), names: map[string]string{"Dublin Connolly": "CNLLY", "Dublin Pearse": "PERSE"}}
			tc.change(&x, d)
			if got := d.corroboratedScheduledDirection(x, Request{Epoch: n}); got != tc.want {
				t.Fatalf("got %t want %t", got, tc.want)
			}
		})
	}
}

func TestInitiallyUnclassifiedBoardOnlyOrigin(t *testing.T) {
	n := time.Date(2026, 12, 14, 11, 0, 0, 0, time.UTC).Unix()
	for _, tc := range []struct {
		name   string
		mutate func(*Train)
		want   bool
	}{
		{"restored explicit direction", func(*Train) {}, true},
		{"direction still missing", func(x *Train) { x.Direction = "" }, false},
		{"different endpoint", func(x *Train) { x.Destination = "Howth" }, false},
		{"origin absent", func(x *Train) { x.Boards = x.Boards[1:] }, false},
		{"source later second", func(x *Train) { x.Boards[0].SourceTime = "2026-12-14T11:00:01.100" }, false},
		{"stale detail", func(x *Train) { x.LastDetail = n - 121 }, false},
		{"reported current position", func(x *Train) { x.ReportedLat = 53.3 }, false},
		{"actual departed", func(x *Train) { x.Stops[0].Departure = n - 1 }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			x := scheduledProofFixture(n)
			x.CurrentStatus = ""
			x.LastCurrent = 0
			for i := range x.Boards {
				x.Boards[i].SourceTime = "2026-12-14T11:00:00.125"
			}
			d := &Day{State: NewState(), names: map[string]string{"Dublin Connolly": "CNLLY"}}
			d.State.Meta[x.ID] = TrainMeta{Code: x.Code, Origin: x.Origin, Destination: x.Destination}
			tc.mutate(&x)
			d.completeInitiallyUnknownDirections(Request{Epoch: n, Available: true, Trains: []Train{x}})
			if got := d.State.Meta[x.ID].Direction; (got == "S") != tc.want {
				t.Fatalf("got %q want completed %v", got, tc.want)
			}
		})
	}
}
