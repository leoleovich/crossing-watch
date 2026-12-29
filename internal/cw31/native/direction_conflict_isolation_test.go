package native

import (
	"context"
	"testing"
)

func TestEngineConflictingUnprovedDirectionDoesNotInvalidateOtherTrain(t *testing.T) {
	const n int64 = 1800000000
	north := sourceDirectionFixture(n, "N")
	north.Stops[1].Departure = 0
	south := Train{ID: "E902|fixture", Code: "E902", Kind: "DART", Direction: "S", Origin: "Howth", Destination: "Bray", CurrentStatus: "R",
		LastCurrent: n, LastDetail: n, LastLocation: "LDWNE", LastEvent: n - 20, ReportedLat: 53.3347, ReportedLon: -6.2298,
		Stops: []Stop{{Code: "GCDK", Kind: "S", Order: 1, Arrival: n - 150, Departure: n - 120, ScheduledA: n - 150, ScheduledD: n - 120},
			{Code: "LDWNE", Kind: "S", Order: 2, Arrival: n - 20, ScheduledA: n - 20, ScheduledD: n + 10},
			{Code: "SMONT", Kind: "S", Order: 3, ScheduledA: n + 90, ScheduledD: n + 120},
			{Code: "SIDNY", Kind: "S", Order: 4, ScheduledA: n + 210, ScheduledD: n + 240},
			{Code: "BTSTN", Kind: "S", Order: 5, ScheduledA: n + 330, ScheduledD: n + 360}}}
	e, err := NewEngine()
	if err != nil {
		t.Fatal(err)
	}
	req := Request{Epoch: n, Available: true, Trains: []Train{north, south}, Routes: map[string][]Stop{north.ID: north.Stops, south.ID: south.Stops}}
	if _, err := e.Predict(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	// Simulate a conflicting field with no fresh movement, current position
	// or retained track capable of proving one direction. Unrelated current
	// source evidence remains valid. The engine cannot assign a direction
	// to this row merely to make the gate grouping fit.
	north.Direction = "S"
	north.LastCurrent = n - 301
	north.LastDetail = n - 301
	north.ReportedLat, north.ReportedLon = 0, 0
	north.Boards = nil
	delete(e.dropout.tracks, north.ID)
	south.LastCurrent = n + 60
	south.LastDetail = n + 60
	req.Epoch = n + 60
	req.Trains = []Train{north, south}
	r, err := e.Predict(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if !r.Available {
		t.Fatal("unproved direction invalidated unrelated forecast")
	}
	shown := false
	for _, ws := range r.Windows {
		for _, w := range ws {
			for _, m := range w.Members {
				if m.ID == north.ID {
					t.Fatal("unproved contradictory member was published")
				}
				if !w.Unavailable && m.ID == south.ID && m.Direction == "S" && m.ETA > n+60 && m.ETA <= n+1860 {
					shown = true
				}
			}
		}
	}
	if !shown {
		t.Fatal("unrelated supported approaching service lost")
	}
}
