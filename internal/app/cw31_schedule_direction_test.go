package app

import (
	"context"
	"testing"
	"time"
)

// All data is synthetic: direction is missing on the initial feed row,
// then becomes known on a consistent ordered service timetable.
func TestCW31RecoversUnknownDirectionFromCurrentSchedule(t *testing.T) {
	ctx := context.Background()
	f, err := newCW31(ctx)
	if err != nil {
		t.Fatal(err)
	}
	n := time.Date(2026, 12, 14, 11, 0, 0, 0, time.UTC).Unix()
	req := syntheticResumeRequest(n)
	req.Trains[0].Direction = ""
	req.Trains[0].Origin = "Bray"
	req.Trains[0].Destination = "Howth"
	req.Trains[0].Stops = nil
	req.Trains[0].CurrentStatus = "N"
	if _, err = f.predict(ctx, req); err != nil {
		t.Fatalf("first unclassified issue: %v", err)
	}
	req = syntheticResumeRequest(n + 45)
	tr := &req.Trains[0]
	tr.Origin, tr.Destination = "Bray", "Howth"
	tr.CurrentStatus = "N"
	for i := range tr.Stops {
		s := &tr.Stops[i]
		s.Arrival, s.Departure = 0, 0
		s.ScheduledA += 240
		s.ScheduledD += 240
	}
	id := tr.ID
	req.Routes[id] = append([]Stop(nil), tr.Stops...)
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
	t.Fatal("confirmed scheduled northbound train still absent from Serpentine forecast")
}
