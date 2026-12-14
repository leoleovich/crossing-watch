package main

import (
	"context"
	"math"
	"testing"
	"time"
)

func currentOnlyNorthDART(n int64) TrainDiagnostic {
	return TrainDiagnostic{ID: "E828|14 Dec 2026", Code: "E828", Direction: "N", CurrentStatus: "R",
		LastCurrent: n, ReportedLat: 53.387, ReportedLon: -6.16163}
}

func TestCW31NorthGhostGuard(t *testing.T) {
	n := time.Date(2026, 12, 14, 16, 13, 0, 0, time.UTC).Unix()
	ghost := currentOnlyNorthDART(n)
	if !cw31CurrentOnlyNorthOfCorridor(ghost, n) {
		t.Fatal("as-issued E828 was not identified")
	}
	cases := map[string]func(*TrainDiagnostic){
		"southbound may approach":   func(x *TrainDiagnostic) { x.Direction = "S" },
		"northbound below Connolly": func(x *TrainDiagnostic) { x.ReportedLat = 53.318 },
		"local to Connolly":         func(x *TrainDiagnostic) { x.ReportedLat = 53.3531 },
		"non DART":                  func(x *TrainDiagnostic) { x.Kind = "Train" },
		"journey known":             func(x *TrainDiagnostic) { x.Origin = "Bray" },
		"destination known":         func(x *TrainDiagnostic) { x.Destination = "Malahide" },
		"board evidence":            func(x *TrainDiagnostic) { x.LastBoard = n - 45 },
		"movement event":            func(x *TrainDiagnostic) { x.LastEvent = n - 90 },
		"route lookup":              func(x *TrainDiagnostic) { x.LastDetail = n - 30 },
		"station evidence":          func(x *TrainDiagnostic) { x.Stops = []Stop{{Code: "SMONT"}} },
		"stale position":            func(x *TrainDiagnostic) { x.LastCurrent = n - 61 },
		"future position":           func(x *TrainDiagnostic) { x.LastCurrent = n + 1 },
		"unknown position":          func(x *TrainDiagnostic) { x.ReportedLat = math.NaN() },
		"not running":               func(x *TrainDiagnostic) { x.CurrentStatus = "N" },
	}
	for name, tweak := range cases {
		t.Run(name, func(t *testing.T) {
			x := ghost
			tweak(&x)
			if cw31CurrentOnlyNorthOfCorridor(x, n) {
				t.Fatalf("dropped %+v", x)
			}
		})
	}
	near := ghost
	near.ID = "E818|14 Dec 2026"
	near.ReportedLat = 53.320
	mixed := cw31Request{Epoch: n, Available: true, Trains: []TrainDiagnostic{near, ghost, near}}
	got := cw31FilterCurrentOnlyGhosts(mixed)
	if !got.Available || len(got.Trains) != 2 || len(mixed.Trains) != 3 || mixed.Trains[1].ID != ghost.ID {
		t.Fatalf("changed original or lost approach: %+v", got)
	}
	got = cw31FilterCurrentOnlyGhosts(cw31Request{Epoch: n, Available: true, Trains: []TrainDiagnostic{ghost}})
	if got.Available || len(got.Trains) != 0 {
		t.Fatalf("ghost-only evidence advertised as available: %+v", got)
	}
}

func TestCW31NorthGhostAndGenuineApproachThroughWorker(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	f, err := newCW31(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer f.close()
	n := time.Date(2026, 12, 14, 16, 13, 0, 0, time.UTC).Unix()
	ghost := currentOnlyNorthDART(n)
	real := TrainDiagnostic{ID: "E818|14 Dec 2026", Code: "E818", Direction: "N", Kind: "DART", CurrentStatus: "R",
		LastDetail: n, LastCurrent: n, ReportedLat: 53.32, Stops: []Stop{
			{Code: "SIDNY", Order: 1, Kind: "S", Arrival: n - 30, Departure: n - 5, ScheduledA: n - 60, ScheduledD: n - 30},
			{Code: "SMONT", Order: 2, Kind: "S", ScheduledA: n + 90, ScheduledD: n + 120},
			{Code: "LDWNE", Order: 3, Kind: "S", ScheduledA: n + 215, ScheduledD: n + 245},
			{Code: "GCDK", Order: 4, Kind: "S", ScheduledA: n + 335, ScheduledD: n + 365},
			{Code: "PERSE", Order: 5, Kind: "S", ScheduledA: n + 460, ScheduledD: n + 490},
		}}
	route := append([]Stop(nil), real.Stops...)
	for i := range route {
		route[i].Arrival, route[i].Departure = 0, 0
	}
	r, err := f.predict(ctx, cw31Request{Epoch: n, Available: true, Trains: []TrainDiagnostic{ghost, real}, Routes: map[string][]Stop{real.ID: route}})
	if err != nil || !r.Available {
		t.Fatalf("worker error: %+v %v", r, err)
	}
	for cx, windows := range r.Windows {
		for _, w := range windows {
			for _, member := range w.Trains {
				if member.ID == ghost.ID {
					t.Fatalf("%s still has E828", cx)
				}
			}
		}
	}
	w := r.Windows["serpentine"]
	if len(w) != 1 || len(w[0].Trains) != 1 || w[0].Trains[0].ID != real.ID {
		t.Fatalf("genuine approach missing: %+v", w)
	}
}
