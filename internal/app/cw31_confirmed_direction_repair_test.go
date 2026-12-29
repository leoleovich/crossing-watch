package app

import (
	"context"
	"testing"
	"time"
)

// Synthetic service fixtures. The first board direction is wrong; later
// chronologically ordered actual station movements establish the right track.
func TestCW31CorrectsEstablishedDirectionWithMovementProof(t *testing.T) {
	t.Setenv("CW_STATE_FILE", "-")
	n := time.Date(2026, 12, 14, 11, 0, 0, 0, time.UTC).Unix()
	for _, tc := range []struct {
		name, code, wrong, correct, origin, dest string
		stations                                 []string
	}{
		{"north", "E818", "S", "N", "Bray", "Howth", []string{"BTSTN", "SIDNY", "SMONT", "LDWNE", "GCDK", "PERSE"}},
		{"south", "E203", "N", "S", "Howth", "Bray", []string{"GCDK", "LDWNE", "SMONT", "SIDNY", "BTSTN", "BROCK"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id := tc.code + "|14 Dec 2026"
			route := []Stop{}
			for i, st := range tc.stations {
				a := n + int64(i*125) - 155
				route = append(route, Stop{Code: st, Kind: "S", Order: i + 1, ScheduledA: a, ScheduledD: a + 30})
			}
			first := append([]Stop(nil), route...)
			first[0].Arrival = n - 125
			first[0].Departure = n - 100
			first[0].Updated = n - 45
			// First poll has one movement, insufficient to establish direction.
			row := TrainDiagnostic{ID: id, Code: tc.code, Direction: tc.wrong, Kind: "DART", Origin: tc.dest, Destination: tc.origin,
				CurrentStatus: "R", LastCurrent: n - 45, LastDetail: n - 45, ReportedLat: 53.32, ReportedLon: -6.22, Stops: first}
			ctx := context.Background()
			eng, err := newCW31(ctx)
			if err != nil {
				t.Fatal(err)
			}
			// The wrong initial evidence may produce no crossing. It must not
			// poison the subsequent correctly observed service.
			_, _ = eng.predict(ctx, cw31Request{Epoch: n - 45, Available: true, Trains: []TrainDiagnostic{row}, Routes: map[string][]Stop{id: route}})
			current := append([]Stop(nil), route...)
			current[0].Arrival = n - 125
			current[0].Departure = n - 100
			current[0].Updated = n
			current[1].Arrival = n - 30
			current[1].Departure = n - 5
			current[1].Updated = n
			row.Direction = tc.correct
			row.Origin = tc.origin
			row.Destination = tc.dest
			row.LastDetail = n
			row.LastCurrent = n
			row.Stops = current
			result, err := eng.predict(ctx, cw31Request{Epoch: n, Available: true, Trains: []TrainDiagnostic{row}, Routes: map[string][]Stop{id: route}})
			if err != nil {
				t.Fatal(err)
			}
			w := result.Windows["serpentine"]
			if !result.Available || len(w) != 1 || len(w[0].Trains) != 1 || w[0].Trains[0].ID != id || w[0].Trains[0].Direction != tc.correct {
				t.Fatalf("after actual direction proof: available=%v Serpentine=%+v", result.Available, w)
			}
		})
	}
}

func TestCW31CorrectsBeforeSecondActualWithCorroboratedRoute(t *testing.T) {
	t.Setenv("CW_STATE_FILE", "-")
	n := time.Date(2026, 12, 14, 11, 0, 0, 0, time.UTC).Unix()
	for _, tc := range []struct {
		name, code, wrong, correct, origin, dest string
		stations                                 []string
	}{
		{"north", "E818", "S", "N", "Bray", "Howth", []string{"BTSTN", "SIDNY", "SMONT", "LDWNE", "GCDK", "PERSE"}},
		{"south", "E203", "N", "S", "Howth", "Bray", []string{"GCDK", "LDWNE", "SMONT", "SIDNY", "BTSTN", "BROCK"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id := tc.code + "|14 Dec 2026"
			route := []Stop{}
			for i, st := range tc.stations {
				a := n + int64(i*125) - 155
				route = append(route, Stop{Code: st, Kind: "S", Order: i + 1, ScheduledA: a, ScheduledD: a + 30})
			}
			first := append([]Stop(nil), route...)
			first[1].Arrival = n - 80
			first[1].Departure = 0
			first[1].Updated = n - 45
			// First poll has one movement, insufficient to establish direction.
			row := TrainDiagnostic{ID: id, Code: tc.code, Direction: tc.wrong, Kind: "DART", Origin: tc.dest, Destination: tc.origin,
				CurrentStatus: "R", LastCurrent: n - 45, LastDetail: n - 45, ReportedLat: 53.32, ReportedLon: -6.22, Stops: first}
			ctx := context.Background()
			eng, err := newCW31(ctx)
			if err != nil {
				t.Fatal(err)
			}
			// The wrong initial evidence may produce no crossing. It must not
			// poison the subsequent correctly observed service.
			_, _ = eng.predict(ctx, cw31Request{Epoch: n - 45, Available: true, Trains: []TrainDiagnostic{row}, Routes: map[string][]Stop{id: route}})
			current := append([]Stop(nil), route...)
			current[1].Arrival = n - 80
			current[1].Departure = n - 5
			current[1].Updated = n
			row.Direction = tc.correct
			row.Origin = tc.origin
			row.Destination = tc.dest
			row.LastDetail = n
			row.LastCurrent = n
			row.Stops = current
			loc := "Departed Sydney Parade"
			if tc.correct == "S" {
				loc = "Departed Lansdowne Road"
			}
			row.Boards = []BoardObservation{
				{Station: tc.stations[2], Seen: n, SourceTime: "2026-12-14T11:00:00", LastLocation: loc, ExpectedArrival: n + 90, ExpectedDeparture: n + 120},
				{Station: tc.stations[3], Seen: n, SourceTime: "2026-12-14T11:00:00", LastLocation: loc, ExpectedArrival: n + 215, ExpectedDeparture: n + 245},
			}
			result, err := eng.predict(ctx, cw31Request{Epoch: n, Available: true, Trains: []TrainDiagnostic{row}, Routes: map[string][]Stop{id: route}})
			if err != nil {
				t.Fatal(err)
			}
			w := result.Windows["serpentine"]
			if !result.Available || len(w) != 1 || len(w[0].Trains) != 1 || w[0].Trains[0].ID != id || w[0].Trains[0].Direction != tc.correct {
				t.Fatalf("after actual direction proof: available=%v Serpentine=%+v", result.Available, w)
			}
		})
	}
}

func TestCW31CorrectsBeforeFirstActualWithThreeBoards(t *testing.T) {
	t.Setenv("CW_STATE_FILE", "-")
	n := time.Date(2026, 12, 14, 11, 0, 0, 0, time.UTC).Unix()
	for _, tc := range []struct {
		name, code, wrong, correct, origin, dest string
		stations                                 []string
	}{
		{"north", "E818", "S", "N", "Bray", "Howth", []string{"BTSTN", "SIDNY", "SMONT", "LDWNE", "GCDK", "PERSE"}},
		{"south", "E203", "N", "S", "Howth", "Bray", []string{"GCDK", "LDWNE", "SMONT", "SIDNY", "BTSTN", "BROCK"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id := tc.code + "|14 Dec 2026"
			route := []Stop{}
			for i, st := range tc.stations {
				a := n + int64(i*125) - 155
				route = append(route, Stop{Code: st, Kind: "S", Order: i + 1, ScheduledA: a, ScheduledD: a + 30})
			}
			first := append([]Stop(nil), route...)

			// First poll has one movement, insufficient to establish direction.
			row := TrainDiagnostic{ID: id, Code: tc.code, Direction: tc.wrong, Kind: "DART", Origin: tc.dest, Destination: tc.origin,
				CurrentStatus: "R", LastCurrent: n - 45, LastDetail: n - 45, ReportedLat: 53.32, ReportedLon: -6.22, Stops: first}
			ctx := context.Background()
			eng, err := newCW31(ctx)
			if err != nil {
				t.Fatal(err)
			}
			// The wrong initial evidence may produce no crossing. It must not
			// poison the subsequent correctly observed service.
			_, _ = eng.predict(ctx, cw31Request{Epoch: n - 45, Available: true, Trains: []TrainDiagnostic{row}, Routes: map[string][]Stop{id: route}})
			current := append([]Stop(nil), route...)

			row.Direction = tc.correct
			row.Origin = tc.origin
			row.Destination = tc.dest
			row.LastDetail = n
			row.LastCurrent = n
			row.Stops = current
			loc := "Departed Booterstown"
			if tc.correct == "S" {
				loc = "Departed Grand Canal Dock"
			}
			row.Boards = []BoardObservation{
				{Station: tc.stations[1], Seen: n, SourceTime: "2026-12-14T11:00:00", LastLocation: loc, ExpectedArrival: n + 35, ExpectedDeparture: n + 65},
				{Station: tc.stations[2], Seen: n, SourceTime: "2026-12-14T11:00:00", LastLocation: loc, ExpectedArrival: n + 90, ExpectedDeparture: n + 120},
				{Station: tc.stations[3], Seen: n, SourceTime: "2026-12-14T11:00:00", LastLocation: loc, ExpectedArrival: n + 215, ExpectedDeparture: n + 245},
			}
			result, err := eng.predict(ctx, cw31Request{Epoch: n, Available: true, Trains: []TrainDiagnostic{row}, Routes: map[string][]Stop{id: route}})
			if err != nil {
				t.Fatal(err)
			}
			w := result.Windows["serpentine"]
			if !result.Available || len(w) != 1 || len(w[0].Trains) != 1 || w[0].Trains[0].ID != id || w[0].Trains[0].Direction != tc.correct {
				t.Fatalf("after actual direction proof: available=%v Serpentine=%+v", result.Available, w)
			}
		})
	}
}

func TestCW31CorrectsScheduledDirectionBeforeDeparture(t *testing.T) {
	t.Setenv("CW_STATE_FILE", "-")
	n := time.Date(2026, 12, 14, 11, 0, 0, 0, time.UTC).Unix()
	for _, tc := range []struct {
		name, code, wrong, correct, origin, dest string
		stations                                 []string
	}{
		{"south", "E203", "N", "S", "Dublin Connolly", "Bray", []string{"CNLLY", "TARA", "PERSE", "GCDK", "LDWNE", "SMONT", "SIDNY", "BTSTN"}},
		{"north", "E818", "S", "N", "Booterstown", "Howth", []string{"BTSTN", "SIDNY", "SMONT", "LDWNE", "GCDK", "PERSE", "TARA", "CNLLY"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id := tc.code + "|14 Dec 2026"
			route := []Stop{}
			boards := []BoardObservation{}
			for i, st := range tc.stations {
				a := n + 120 + int64(i*125)
				kind := "S"
				if i == 0 {
					kind = "O"
				}
				route = append(route, Stop{Code: st, Kind: kind, Order: i + 1, ScheduledA: a, ScheduledD: a + 30})
				boards = append(boards, BoardObservation{Station: st, Seen: n, SourceTime: "2026-12-14T11:00:00", ExpectedArrival: a, ExpectedDeparture: a + 30})
			}
			ctx := context.Background()
			eng, err := newCW31(ctx)
			if err != nil {
				t.Fatal(err)
			}
			row := TrainDiagnostic{ID: id, Code: tc.code, Direction: tc.wrong, Kind: "DART", Origin: tc.dest, Destination: tc.origin,
				CurrentStatus: "N", LastCurrent: n - 45, LastDetail: n - 45, Stops: route}
			first := eng
			_, _ = first.predict(ctx, cw31Request{Epoch: n - 45, Available: true, Trains: []TrainDiagnostic{row}, Routes: map[string][]Stop{id: route}})
			row.Direction = tc.correct
			row.Origin = tc.origin
			row.Destination = tc.dest
			row.LastDetail = n
			row.LastCurrent = n
			row.Boards = boards
			result, err := eng.predict(ctx, cw31Request{Epoch: n, Available: true, Trains: []TrainDiagnostic{row}, Routes: map[string][]Stop{id: route}})
			if err != nil {
				t.Fatal(err)
			}
			w := result.Windows["serpentine"]
			if !result.Available || len(w) != 1 || len(w[0].Trains) != 1 || w[0].Trains[0].ID != id || w[0].Trains[0].Direction != tc.correct {
				t.Fatalf("scheduled direction not repaired: available=%v Serpentine=%+v", result.Available, w)
			}
		})
	}
}

func TestCW31CorrectsFirstConflictingScheduledDirection(t *testing.T) {
	t.Setenv("CW_STATE_FILE", "-")
	n := time.Date(2026, 12, 14, 11, 0, 0, 0, time.UTC).Unix()
	for _, tc := range []struct {
		name, code, wrong, correct, origin, dest string
		stations                                 []string
	}{
		{"south", "E203", "N", "S", "Dublin Connolly", "Bray", []string{"CNLLY", "TARA", "PERSE", "GCDK", "LDWNE", "SMONT", "SIDNY", "BTSTN"}},
		{"north", "E818", "S", "N", "Booterstown", "Howth", []string{"BTSTN", "SIDNY", "SMONT", "LDWNE", "GCDK", "PERSE", "TARA", "CNLLY"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id := tc.code + "|14 Dec 2026"
			route := []Stop{}
			boards := []BoardObservation{}
			for i, st := range tc.stations {
				a := n + 120 + int64(i*125)
				kind := "S"
				if i == 0 {
					kind = "O"
				}
				route = append(route, Stop{Code: st, Kind: kind, Order: i + 1, ScheduledA: a, ScheduledD: a + 30})
				boards = append(boards, BoardObservation{Station: st, Seen: n, SourceTime: "2026-12-14T11:00:00", ExpectedArrival: a, ExpectedDeparture: a + 30})
			}
			raw := cw31Request{Epoch: n, Available: true, Trains: []TrainDiagnostic{{ID: id, Code: tc.code, Direction: tc.wrong, Kind: "DART", Origin: tc.origin, Destination: tc.dest, CurrentStatus: "N", LastCurrent: n, LastDetail: n, Stops: route, Boards: boards}}, Routes: map[string][]Stop{id: route}}
			eng, err := newCW31(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			result, err := eng.predict(context.Background(), raw)
			if err != nil {
				t.Fatal(err)
			}
			if raw.Trains[0].Direction != tc.wrong {
				t.Fatal("raw diagnostics mutated")
			}
			w := result.Windows["serpentine"]
			if !result.Available || len(w) != 1 || len(w[0].Trains) != 1 || w[0].Trains[0].Direction != tc.correct {
				t.Fatalf("first conflicting direction was not corrected: %+v", w)
			}
		})
	}
}

func TestCW31CorrectedDirectionValidationIsScoped(t *testing.T) {
	n := int64(10000)
	id := "synthetic"
	req := cw31Request{Epoch: n, Available: true, Trains: []TrainDiagnostic{{ID: id, Direction: "S"}}}
	result := cw31Response{Epoch: n, Available: true, Windows: map[string][]Window{}}
	for _, c := range crossings {
		result.Windows[c.ID] = nil
	}
	result.Windows["serpentine"] = []Window{{Start: n + 60, End: n + 120, NominalCount: 1, Trains: []Train{{ID: id, Direction: "N"}}}}
	if err := validateCW31WithCarry(result, req, nil); err == nil {
		t.Fatal("uncorroborated conflict passed")
	}
	if err := validateCW31WithCorrections(result, req, nil, map[string]string{id: "N"}); err != nil {
		t.Fatal(err)
	}
	for _, proof := range []map[string]string{{id: "S"}, {id: "bad"}, {"absent": "N"}} {
		if err := validateCW31WithCorrections(result, req, nil, proof); err == nil {
			t.Fatal("invalid proof accepted")
		}
	}
	if req.Trains[0].Direction != "S" {
		t.Fatal("raw direction mutated")
	}
}

func TestCW31UnresolvedDirectionDoesNotBlankUnrelatedTrain(t *testing.T) {
	t.Setenv("CW_STATE_FILE", "-")
	n := time.Date(2026, 12, 14, 11, 0, 0, 0, time.UTC).Unix()
	eng, err := newCW31(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	req := syntheticOpposingDirectionRequest(n)
	first, err := eng.predict(context.Background(), req)
	if err != nil || !first.Available {
		t.Fatalf("first: %v", err)
	}
	missing := req.Trains[1].ID
	req.Epoch = n + 45
	for i := range req.Trains {
		req.Trains[i].LastCurrent = n + 45
		req.Trains[i].LastDetail = n + 45
	}
	req.Trains[1].Direction = ""
	req.Trains[1].LastCurrent = n - 200
	req.Trains[1].LastDetail = n - 200
	req.Trains[1].Boards = nil
	got, err := eng.predict(context.Background(), req)
	if err != nil || !got.Available {
		t.Fatalf("unproved direction blanked unrelated train: %v", err)
	}
	otherFound := false
	for _, ws := range got.Windows {
		for _, w := range ws {
			for _, m := range w.Trains {
				if m.ID == missing {
					t.Fatal("unproved service still forecast")
				}
				if m.ID == req.Trains[0].ID {
					otherFound = true
				}
			}
		}
	}
	if !otherFound {
		t.Fatal("unrelated direction-supported forecast missing")
	}
}
