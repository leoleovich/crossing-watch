package main

import (
	"context"
	"testing"
	"time"
)

func TestCW31WorkerFeedOutageAndLive(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	f, err := newCW31(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer f.close()
	n := time.Date(2026, 12, 14, 11, 0, 0, 0, time.UTC).Unix()
	id := "E818|14 Dec 2026"
	train := TrainDiagnostic{
		ID: id, Code: "E818", Direction: "N", Kind: "DART", CurrentStatus: "R",
		LastDetail: n, LastCurrent: n, ReportedLat: 53.32,
		Stops: []Stop{
			{Code: "SIDNY", Order: 1, Kind: "S", Arrival: n - 30, Departure: n - 5, ScheduledA: n - 60, ScheduledD: n - 30},
			{Code: "SMONT", Order: 2, Kind: "S", ScheduledA: n + 90, ScheduledD: n + 120},
			{Code: "LDWNE", Order: 3, Kind: "S", ScheduledA: n + 215, ScheduledD: n + 245},
			{Code: "GCDK", Order: 4, Kind: "S", ScheduledA: n + 335, ScheduledD: n + 365},
			{Code: "PERSE", Order: 5, Kind: "S", ScheduledA: n + 460, ScheduledD: n + 490},
		},
	}
	route := append([]Stop(nil), train.Stops...)
	for i := range route {
		route[i].Arrival, route[i].Departure = 0, 0
	}
	r, err := f.predict(ctx, cw31Request{Epoch: n, Available: true, Trains: []TrainDiagnostic{train}, Routes: map[string][]Stop{id: route}})
	if err != nil || !r.Available {
		t.Fatalf("valid train: %+v %v", r, err)
	}
	w := r.Windows["serpentine"]
	if len(w) != 1 || len(w[0].Trains) != 1 || w[0].Trains[0].ID != id || w[0].Trains[0].Basis != "cw3.1" {
		t.Fatalf("Serpentine: %+v", w)
	}
	for i, req := range []cw31Request{
		{Epoch: n + 1, Available: false, Trains: []TrainDiagnostic{train}},
		{Epoch: n + 2, Available: true},
	} {
		got, err := f.predict(ctx, req)
		if got.Available || len(got.Windows) != 0 || err != nil {
			t.Fatalf("outage %d: %+v %v", i, got, err)
		}
	}
	// A known outage never revives a cached clear-road display.
	got := forecastForDisplay(Snapshot{ForecastModel: "cw3.1", Mode: "unavailable", Fetched: n + 1}, Snapshot{Mode: "live", Fetched: n, Windows: r.Windows}, n+2)
	if got.Mode != "unavailable" || len(got.Windows) != 0 {
		t.Fatalf("outage was masked: %+v", got)
	}
}

func TestCW31ValidationRejectsInvalidPayload(t *testing.T) {
	n := time.Now().Unix()
	in := cw31Request{Epoch: n, Available: true, Trains: []TrainDiagnostic{{ID: "a", Direction: "N"}}}
	w := map[string][]Window{}
	for _, c := range crossings {
		w[c.ID] = nil
	}
	x := Window{Start: n, End: n + 90, NominalCount: 1, Trains: []Train{{ID: "a", Direction: "N"}}}
	w["lansdowne"] = []Window{x, x}
	if validateCW31(cw31Response{Available: true, Windows: w}, in) == nil {
		t.Fatal("duplicate/overlap accepted")
	}
	w["lansdowne"] = []Window{x}
	in.Available = false
	if validateCW31(cw31Response{Available: true, Windows: w}, in) == nil {
		t.Fatal("outage masked")
	}
}
