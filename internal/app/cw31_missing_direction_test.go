package app

import (
	"context"
	"testing"
	"time"
)

// All times and records are synthetic. A train initially unknown in the
// feed later reports two actual stops moving in the same track direction.
func TestCW31RecoversInitiallyUnknownDirection(t *testing.T) {
	ctx := context.Background()
	f, err := newCW31(ctx)
	if err != nil {
		t.Fatal(err)
	}
	n := time.Date(2026, 12, 14, 11, 0, 0, 0, time.UTC).Unix()
	req := syntheticResumeRequest(n)
	req.Trains[0].Direction = ""
	req.Trains[0].Stops = nil
	req.Trains[0].CurrentStatus = "N"
	if _, err = f.predict(ctx, req); err != nil {
		t.Fatalf("first unclassified issue: %v", err)
	}
	req = syntheticResumeRequest(n + 45)
	// Add a genuinely earlier northbound approach marker.
	a := Stop{Code: "BTSTN", Kind: "S", Order: 0, Arrival: n - 150, Departure: n - 120, ScheduledA: n - 180, ScheduledD: n - 150}
	req.Trains[0].Stops = append([]Stop{a}, req.Trains[0].Stops...)
	id := req.Trains[0].ID
	a.Arrival, a.Departure = 0, 0
	req.Routes[id] = append([]Stop{a}, req.Routes[id]...)
	got, err := f.predict(ctx, req)
	if err != nil || !got.Available {
		t.Fatalf("second known issue: %v %v", got.Available, err)
	}
	for _, w := range got.Windows["serpentine"] {
		for _, tr := range w.Trains {
			if tr.ID == id && tr.Direction == "N" {
				return
			}
		}
	}
	t.Fatal("confirmed northbound train still absent from Serpentine forecast")
}
