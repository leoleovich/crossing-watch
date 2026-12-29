package native

import (
	"testing"
	"time"
)

// A fresh upstream arrival and independently corroborated current station
// contradict a very early downstream pair. Verify the actual ingest path
// removes only those invalid clocks rather than merely hiding a UI window.
func TestContradictedPairIngest(t *testing.T) {
	const n int64 = 1800000000
	const id = "E900|fixture"
	d := &Day{State: NewState(), names: map[string]string{"Dublin Connolly": "CNLLY"}}
	a, b := Key{Code: "GCDK", Event: "A"}, Key{Code: "GCDK", Event: "D"}
	d.State.Stamps[id] = map[Key][]Stamp{a: {{At: float64(n - 200), Time: float64(n - 1000)}}, b: {{At: float64(n - 200), Time: float64(n - 990)}}}
	row := Train{ID: id, Code: "E900", Kind: "DART", Direction: "S", CurrentStatus: "R", LastLocation: "CNLLY", ReportedLat: 53.3531, ReportedLon: -6.2459, LastCurrent: n, LastDetail: n - 10, LastEvent: n - 100,
		Stops: []Stop{{Code: "CNLLY", Kind: "S", Order: 1, Arrival: n - 100, ScheduledA: n - 120}, {Code: "TARA", Kind: "S", Order: 2, ScheduledA: n + 10}, {Code: "GCDK", Kind: "S", Order: 3, Arrival: n - 1000, Departure: n - 990, ScheduledA: n + 300}, {Code: "LDWNE", Kind: "S", Order: 4, ScheduledA: n + 500}}}
	clock := time.Unix(n, 0).UTC().Format(time.RFC3339)
	row.Boards = []Board{{Station: "GCDK", Seen: n, SourceTime: clock, LastLocation: "Departed Dublin Connolly", ExpectedArrival: n + 300}, {Station: "LDWNE", Seen: n, SourceTime: clock, LastLocation: "Departed Dublin Connolly", ExpectedArrival: n + 500}}
	if err := d.Ingest(float64(n), []Train{row}, nil, 0); err != nil {
		t.Fatal(err)
	}
	if len(d.State.Stamps[id][a]) != 0 || len(d.State.Stamps[id][b]) != 0 {
		t.Fatal("contradictory downstream clocks still present")
	}
	if len(d.State.Stamps[id][Key{Code: "CNLLY", Event: "A"}]) != 1 {
		t.Fatal("confirmed upstream arrival lost")
	}
	if row.Stops[2].Arrival != n-1000 || row.Stops[2].Departure != n-990 {
		t.Fatal("raw feed modified")
	}
	// Old repeated data must stay rejected without fresh corroboration.
	row.LastCurrent = 0
	if err := d.Ingest(float64(n+60), []Train{row}, nil, 0); err != nil {
		t.Fatal(err)
	}
	if len(d.State.Stamps[id][a]) != 0 || len(d.State.Stamps[id][b]) != 0 {
		t.Fatal("invalid clocks returned")
	}
}
