package native

import (
	"bytes"
	"encoding/gob"
	"testing"
	"time"
)

func contradictedFixture() (*Day, Train, int64, Key, Key) {
	const n int64 = 1800000000
	const id = "E900|fixture"
	current, suspect := "CNLLY", "GCDK"
	k1, k2 := Key{Code: suspect, Event: "A"}, Key{Code: suspect, Event: "D"}
	d := &Day{State: NewState(), names: map[string]string{"Dublin Connolly": current}}
	d.State.Stamps[id] = map[Key][]Stamp{k1: {{At: float64(n - 200), Time: float64(n - 1000)}}, k2: {{At: float64(n - 200), Time: float64(n - 990)}}}
	row := Train{ID: id, Code: "E900", Kind: "DART", Direction: "S", CurrentStatus: "R", LastLocation: current, ReportedLat: 53.3531, ReportedLon: -6.2459, LastCurrent: n, LastDetail: n - 10, LastEvent: n - 100,
		Stops: []Stop{{Code: current, Kind: "S", Order: 1, Arrival: n - 100, ScheduledA: n - 120}, {Code: "TARA", Kind: "S", Order: 2, ScheduledA: n + 10}, {Code: suspect, Kind: "S", Order: 3, Arrival: n - 1000, Departure: n - 990, ScheduledA: n + 300}, {Code: "LDWNE", Kind: "S", Order: 4, ScheduledA: n + 500}}}
	clock := time.Unix(n, 0).UTC().Format(time.RFC3339)
	row.Boards = []Board{{Station: suspect, Seen: n, SourceTime: clock, LastLocation: "Departed Dublin Connolly", ExpectedArrival: n + 300}, {Station: "LDWNE", Seen: n, SourceTime: clock, LastLocation: "Departed Dublin Connolly", ExpectedArrival: n + 500}}
	return d, row, n, k1, k2
}

func TestContradictedMovementExactValueQuarantine(t *testing.T) {
	d, row, n, a, b := contradictedFixture()
	got := d.quarantineContradictedMovement(row, float64(n), 0)
	if got.Stops[2].Arrival != 0 || got.Stops[2].Departure != 0 || row.Stops[2].Arrival == 0 || len(d.State.Stamps[row.ID][a]) != 0 || len(d.State.Stamps[row.ID][b]) != 0 {
		t.Fatalf("invalid pair not isolated: %+v", got.Stops)
	}
	if got.Stops[0].Arrival != row.Stops[0].Arrival {
		t.Fatal("valid current movement removed")
	}
	// A checkpoint and stale carried row must not reintroduce the exact pair.
	var buf bytes.Buffer
	if err := gob.NewEncoder(&buf).Encode(d.State); err != nil {
		t.Fatal(err)
	}
	var restored State
	if err := gob.NewDecoder(&buf).Decode(&restored); err != nil {
		t.Fatal(err)
	}
	d.State = &restored
	row.LastCurrent = 0
	got = d.quarantineContradictedMovement(row, float64(n+60), 0)
	if got.Stops[2].Arrival != 0 || got.Stops[2].Departure != 0 {
		t.Fatal("stale pair returned after checkpoint")
	}
	row.Stops[2].Arrival = n + 220
	row.Stops[2].Departure = n + 250
	got = d.quarantineContradictedMovement(row, float64(n+300), 0)
	if got.Stops[2].Arrival != n+220 || got.Stops[2].Departure != n+250 {
		t.Fatal("revised movement removed")
	}
}

func TestContradictedMovementRequiresIndependentCurrentEvidence(t *testing.T) {
	for _, name := range []string{"missing position", "stale current", "stale detail", "one board", "different board location", "downstream observed", "duplicate route", "order consistent", "expected arrival past", "no actual upstream"} {
		t.Run(name, func(t *testing.T) {
			d, row, n, a, _ := contradictedFixture()
			switch name {
			case "missing position":
				row.ReportedLat = 0
			case "stale current":
				row.LastCurrent = n - 61
			case "stale detail":
				row.LastDetail = n - 121
			case "one board":
				row.Boards = row.Boards[:1]
			case "different board location":
				row.Boards[1].LastLocation = "Departed Tara Street"
			case "downstream observed":
				row.Stops[3].Arrival = n - 60
			case "duplicate route":
				row.Stops[3].Code = row.Stops[0].Code
			case "order consistent":
				row.Stops[2].Arrival = n - 70
				row.Stops[2].Departure = n - 60
			case "expected arrival past":
				row.Boards[0].ExpectedArrival = n - 1
			case "no actual upstream":
				row.Stops[0].Arrival = 0
			}
			orig := row.Stops[2]
			got := d.quarantineContradictedMovement(row, float64(n), 0)
			if got.Stops[2] != orig || len(d.State.Stamps[row.ID][a]) != 1 || len(d.State.ContradictedStamps) > 0 {
				t.Fatal("uncorroborated movement modified")
			}
		})
	}
}
