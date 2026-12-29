package app

import (
	"context"
	"reflect"
	"testing"
	"time"
)

func TestCW31DatedRouteCannotEraseApproachingTrain(t *testing.T) {
	t.Setenv("CW_STATE_FILE", "-")
	ctx := context.Background()
	n := time.Date(2026, 12, 14, 0, 1, 0, 0, time.UTC).Unix()
	prior, today := "E818|13 Dec 2026", "E818|14 Dec 2026"
	a := TrainDiagnostic{ID: prior, Code: "E818", Direction: "N", Kind: "DART", CurrentStatus: "R", LastDetail: n, LastCurrent: n, Origin: "Bray", Destination: "Howth", Stops: []Stop{
		{Code: "SIDNY", Order: 1, Kind: "S", Arrival: n - 30, Departure: n - 5, ScheduledA: n - 60, ScheduledD: n - 30},
		{Code: "SMONT", Order: 2, Kind: "S", ScheduledA: n + 90, ScheduledD: n + 120},
		{Code: "LDWNE", Order: 3, Kind: "S", ScheduledA: n + 215, ScheduledD: n + 245},
		{Code: "GCDK", Order: 4, Kind: "S", ScheduledA: n + 335, ScheduledD: n + 365},
		{Code: "PERSE", Order: 5, Kind: "S", ScheduledA: n + 460, ScheduledD: n + 490},
	}}
	b := TrainDiagnostic{ID: today, Code: "E818", Direction: "S", Kind: "DART", CurrentStatus: "N", LastDetail: n, LastCurrent: n, Origin: "Malahide", Destination: "Connolly", Stops: []Stop{{Code: "CNLLY", Order: 2, Kind: "T", ScheduledA: n + 3600}}}
	ra := append([]Stop(nil), a.Stops...)
	for i := range ra {
		ra[i].Arrival, ra[i].Departure = 0, 0
	}
	rb := []Stop{{Code: "MHIDE", Order: 1, Kind: "O", ScheduledD: n + 2500}, {Code: "CNLLY", Order: 2, Kind: "T", ScheduledA: n + 3600}}
	one, err := newCW31(ctx)
	if err != nil {
		t.Fatal(err)
	}
	alone, err := one.predict(ctx, cw31Request{Epoch: n, Available: true, Trains: []TrainDiagnostic{a}, Routes: map[string][]Stop{prior: ra}})
	if err != nil || !alone.Available {
		t.Fatalf("isolated: %v", err)
	}
	if len(alone.Windows["serpentine"]) == 0 {
		t.Fatal("fixture did not forecast approaching train")
	}
	for _, input := range [][]TrainDiagnostic{{a, b}, {b, a}} {
		mix, err := newCW31(ctx)
		if err != nil {
			t.Fatal(err)
		}
		req := cw31Request{Epoch: n, Available: true, Trains: input, Routes: map[string][]Stop{prior: ra, today: rb}}
		got, err := mix.predict(ctx, req)
		if err != nil || !got.Available {
			t.Fatalf("mixed: %v", err)
		}
		if !reflect.DeepEqual(got.Windows, alone.Windows) {
			t.Fatalf("unrelated dated route changed the real approach: isolated %+v; mixed %+v", alone.Windows["serpentine"], got.Windows["serpentine"])
		}
		// Retained exact route must survive a resume with no fresh route request.
		saved, err := mix.model.MarshalResume(n)
		if err != nil {
			t.Fatal(err)
		}
		resumed, err := newCW31(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if err := resumed.model.RestoreResume(saved, n+45, 0); err != nil {
			t.Fatal(err)
		}
		req.Epoch = n + 45
		req.Routes = nil
		live, err := mix.predict(ctx, req)
		if err != nil {
			t.Fatal(err)
		}
		restored, err := resumed.predict(ctx, req)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(live, restored) {
			t.Fatal("exact service route lost after restart")
		}
	}
}
