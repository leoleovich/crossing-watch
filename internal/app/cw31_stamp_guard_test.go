package app

import (
	"reflect"
	"testing"
)

func TestConflictingMovementQuarantinesIsolatedStamp(t *testing.T) {
	const n int64 = 10_000
	train := TrainDiagnostic{
		ID: "synthetic", State: "departed", Direction: "S", CurrentStatus: "R",
		LastLocation: "GCDK", LastEvent: n - 70,
		ReportedLat: 53.33,
		Boards:      []BoardObservation{{Station: "GCDK", LastLocation: "Departed Tara Street"}, {Station: "LDWNE", LastLocation: "Departed Grand Canal Dock", ExpectedDeparture: n + 600}},
		Stops: []Stop{
			{Code: "GCDK", Order: 3, Kind: "S", Arrival: n - 80, Departure: n - 70, Updated: n - 10, ScheduledA: n + 700, ExpectedA: n + 900},
			{Code: "TARA", Order: 1, Kind: "S", Updated: n - 10, ScheduledD: n + 125, ExpectedD: n + 500},
			{Code: "PERSE", Order: 2, Kind: "S", Updated: n - 10, ScheduledD: n + 200, ExpectedD: n + 600},
		},
	}
	req := cw31Request{Epoch: n, Available: true, Trains: []TrainDiagnostic{train}}
	out := cw31GuardConflictingMovement(req).Trains[0]
	if out.Stops[0].Arrival != 0 || out.Stops[0].Departure != 0 || out.LastEvent != 0 || out.State != "scheduled" {
		t.Fatalf("contradictory isolated event was kept: %+v", out)
	}
	if out.Stops[0].ScheduledA != n+700 || out.Stops[0].ExpectedA != n+900 || out.ReportedLat != train.ReportedLat ||
		out.Boards[0] != train.Boards[0] || out.Boards[1].LastLocation != "" || out.Boards[1].ExpectedDeparture != n+600 {
		t.Fatalf("unrelated inputs changed or disputed location kept: %+v", out)
	}
	if req.Trains[0].LastEvent != n-70 || req.Trains[0].Stops[0].Departure != n-70 || req.Trains[0].Boards[1].LastLocation == "" {
		t.Fatal("mutated the provider snapshot")
	}
	cases := map[string]func(*TrainDiagnostic){
		"recorded upstream movement": func(q *TrainDiagnostic) { q.Stops[1].Departure = n - 150 },
		"one upstream call":          func(q *TrainDiagnostic) { q.Stops[2].ExpectedD = n },
		"one order, duplicated":      func(q *TrainDiagnostic) { q.Stops[2].Order = q.Stops[1].Order },
		"different update batches":   func(q *TrainDiagnostic) { q.Stops[2].Updated-- },
		"stale movement reply": func(q *TrainDiagnostic) {
			for i := range q.Stops {
				q.Stops[i].Updated = n - 151
			}
		},
		"genuine short early arrival": func(q *TrainDiagnostic) { q.Stops[0].ScheduledA = n + 180 },
		"real downstream movement":    func(q *TrainDiagnostic) { q.Stops = append(q.Stops, Stop{Code: "LDWNE", Order: 4, Arrival: n - 5}) },
	}
	for name, tweak := range cases {
		t.Run(name, func(t *testing.T) {
			u := train
			u.Stops = append([]Stop(nil), u.Stops...)
			tweak(&u)
			in := cw31Request{Epoch: n, Trains: []TrainDiagnostic{u}}
			if got := cw31GuardConflictingMovement(in); !reflect.DeepEqual(in, got) {
				t.Fatalf("quarantined without sufficiently conflicting evidence: %+v", got)
			}
		})
	}
}
