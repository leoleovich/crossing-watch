package native

import (
	"testing"
	"time"
)

func TestCorroboratedApproachDirection(t *testing.T) {
	n := time.Date(2026, 12, 14, 11, 0, 0, 0, time.UTC).Unix()
	for _, tc := range []struct {
		name   string
		change func(*Train, *Day)
		want   bool
	}{
		{"independent signals", func(*Train, *Day) {}, true},
		{"one board", func(x *Train, d *Day) { x.Boards = x.Boards[:1] }, false},
		{"disagreeing locations", func(x *Train, d *Day) { x.Boards[1].LastLocation = "other" }, false},
		{"stale board", func(x *Train, d *Day) { x.Boards[1].Seen = n - 120 }, false},
		{"opposite expected order", func(x *Train, d *Day) { x.Boards[1].ExpectedArrival = n + 5 }, false},
		{"route order contradicts current", func(x *Train, d *Day) { x.Stops[1].Order = 4 }, false},
		{"no actual", func(x *Train, d *Day) { x.Stops[1].Arrival = 0; x.Stops[1].Departure = 0 }, false},
		{"prior actual opposite", func(x *Train, d *Day) {
			d.State.Stamps[x.ID] = map[Key][]Stamp{{Code: "SMONT", Event: "D"}: {{At: float64(n - 90), Time: float64(n - 80)}}, {Code: "SIDNY", Event: "A"}: {{At: float64(n - 45), Time: float64(n - 30)}}}
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			x := confirmedDirectionFixture(n)
			x.Stops[0].Arrival = 0
			x.Stops[0].Departure = 0
			x.Boards = []Board{
				{Station: "SMONT", Seen: n, SourceTime: "2026-12-14T11:00:00", LastLocation: "Departed Sydney Parade", ExpectedArrival: n + 90, ExpectedDeparture: n + 120},
				{Station: "LDWNE", Seen: n, SourceTime: "2026-12-14T11:00:00", LastLocation: "Departed Sydney Parade", ExpectedArrival: n + 215, ExpectedDeparture: n + 245},
			}
			d := &Day{State: NewState()}
			tc.change(&x, d)
			if got := d.corroboratedApproachDirection(x, Request{Epoch: n}); got != tc.want {
				t.Fatalf("got %t want %t", got, tc.want)
			}
		})
	}
}

func TestPreEntryDirectionThreeBoardsAndNoPriorActual(t *testing.T) {
	n := time.Date(2026, 12, 14, 11, 0, 0, 0, time.UTC).Unix()
	x := confirmedDirectionFixture(n)
	for i := range x.Stops {
		x.Stops[i].Arrival = 0
		x.Stops[i].Departure = 0
	}
	x.Boards = []Board{
		{Station: "SIDNY", Seen: n, SourceTime: "2026-12-14T11:00:00", LastLocation: "Departed Booterstown", ExpectedArrival: n + 35, ExpectedDeparture: n + 65},
		{Station: "SMONT", Seen: n, SourceTime: "2026-12-14T11:00:00", LastLocation: "Departed Booterstown", ExpectedArrival: n + 90, ExpectedDeparture: n + 120},
		{Station: "LDWNE", Seen: n, SourceTime: "2026-12-14T11:00:00", LastLocation: "Departed Booterstown", ExpectedArrival: n + 215, ExpectedDeparture: n + 245},
	}
	d := &Day{State: NewState()}
	if !d.corroboratedApproachDirection(x, Request{Epoch: n}) {
		t.Fatal("three-board direction proof rejected")
	}
	two := x
	two.Boards = two.Boards[:2]
	if d.corroboratedApproachDirection(two, Request{Epoch: n}) {
		t.Fatal("two boards without actual station admitted")
	}
	d.State.Stamps[x.ID] = map[Key][]Stamp{{Code: "BTSTN", Event: "D"}: {{At: float64(n - 30), Time: float64(n - 35)}}}
	if d.corroboratedApproachDirection(x, Request{Epoch: n}) {
		t.Fatal("lost prior actual progress treated as pre-entry")
	}
}
