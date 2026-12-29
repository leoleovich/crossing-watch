package app

import (
	"context"
	"reflect"
	"testing"
	"time"
)

func TestCW31DisappearanceDoesNotConfirmFutureMovement(t *testing.T) {
	t.Setenv("CW_STATE_FILE", "-")
	ctx := context.Background()
	n := time.Date(2026, 12, 14, 8, 1, 0, 0, time.UTC).Unix()
	id := "E818|14 Dec 2026"
	a := TrainDiagnostic{ID: id, Code: "E818", Direction: "N", Kind: "DART", CurrentStatus: "R", LastDetail: n, LastCurrent: n, Origin: "Bray", Destination: "Howth", Stops: []Stop{
		{Code: "SIDNY", Order: 1, Kind: "S", Arrival: n - 30, Departure: n - 5, ScheduledA: n - 60, ScheduledD: n - 30},
		{Code: "SMONT", Order: 2, Kind: "S", ScheduledA: n + 90, ScheduledD: n + 120},
		{Code: "LDWNE", Order: 3, Kind: "S", ScheduledA: n + 215, ScheduledD: n + 245},
		{Code: "GCDK", Order: 4, Kind: "S", ScheduledA: n + 335, ScheduledD: n + 365},
		{Code: "PERSE", Order: 5, Kind: "S", ScheduledA: n + 460, ScheduledD: n + 490},
	}}
	b := TrainDiagnostic{ID: "E999|14 Dec 2026", Code: "E999", Direction: "S", Kind: "DART", CurrentStatus: "R", LastDetail: n, LastCurrent: n, Origin: "Howth", Destination: "Connolly", Stops: []Stop{
		{Code: "HOWTH", Order: 1, Kind: "O", Departure: n - 60, ScheduledD: n - 60},
		{Code: "CNLLY", Order: 2, Kind: "T", ScheduledA: n + 900},
	}}
	ra := append([]Stop(nil), a.Stops...)
	for i := range ra {
		ra[i].Arrival, ra[i].Departure = 0, 0
	}
	rb := append([]Stop(nil), b.Stops...)
	rb[0].Departure = 0
	req := cw31Request{Epoch: n, Available: true, Trains: []TrainDiagnostic{a, b}, Routes: map[string][]Stop{id: ra, b.ID: rb}}
	fault := req
	fault.Trains = append([]TrainDiagnostic(nil), req.Trains...)
	fault.Trains[0].Stops = append([]Stop(nil), a.Stops...)
	fault.Trains[0].Stops[3].Arrival = n + 70
	fault.Trains[0].Stops[3].Departure = n + 75
	clean, err := newCW31(ctx)
	if err != nil {
		t.Fatal(err)
	}
	corrupt, err := newCW31(ctx)
	if err != nil {
		t.Fatal(err)
	}
	first, err := clean.predict(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	f, err := corrupt.predict(ctx, fault)
	if err != nil || !reflect.DeepEqual(first, f) {
		t.Fatalf("future movement changed issue before disappearance: %v", err)
	}
	if len(first.Windows["serpentine"]) == 0 {
		t.Fatal("fixture missing prior approach")
	}
	missing := req
	missing.Epoch = n + 90
	missing.Trains = []TrainDiagnostic{b}
	want, err := clean.predict(ctx, missing)
	if err != nil {
		t.Fatal(err)
	}
	got, err := corrupt.predict(ctx, missing)
	if err != nil {
		t.Fatal(err)
	}
	if len(want.Windows["serpentine"]) == 0 {
		t.Fatal("fixture missing supported carried approach")
	}
	if !reflect.DeepEqual(want, got) {
		t.Fatalf("future movement changed carried forecast: got %+v want %+v", got.Windows["serpentine"], want.Windows["serpentine"])
	}
	if fault.Trains[0].Stops[3].Departure != n+75 {
		t.Fatal("mutated diagnostics")
	}
}
