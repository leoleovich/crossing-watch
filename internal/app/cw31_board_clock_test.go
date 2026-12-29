package app

import (
	"context"
	"reflect"
	"testing"
	"time"
)

func TestCW31FutureBoardCannotEraseApproachingTrain(t *testing.T) {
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
	ra := append([]Stop(nil), a.Stops...)
	for i := range ra {
		ra[i].Arrival, ra[i].Departure = 0, 0
	}
	req := cw31Request{Epoch: n, Available: true, Trains: []TrainDiagnostic{a}, Routes: map[string][]Stop{id: ra}}
	one, err := newCW31(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want, err := one.predict(ctx, req)
	if err != nil || !want.Available || len(want.Windows["serpentine"]) == 0 {
		t.Fatalf("fixture missing expected approaching train: %+v %v", want, err)
	}
	for name, row := range map[string]BoardObservation{
		"future source":  {Station: "PERSE", Seen: n, SourceTime: time.Unix(n+120, 0).UTC().Format("2006-01-02T15:04:05"), LastLocation: "Departed Grand Canal Dock", ExpectedArrival: n + 460},
		"future receipt": {Station: "PERSE", Seen: n + 120, SourceTime: time.Unix(n-5, 0).UTC().Format("2006-01-02T15:04:05"), LastLocation: "Departed Grand Canal Dock", ExpectedArrival: n + 460},
	} {
		t.Run(name, func(t *testing.T) {
			other, err := newCW31(ctx)
			if err != nil {
				t.Fatal(err)
			}
			fault := req
			fault.Trains = append([]TrainDiagnostic(nil), req.Trains...)
			fault.Trains[0].Boards = []BoardObservation{row}
			got, err := other.predict(ctx, fault)
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("future board changed actual approaching forecast: got %+v, want %+v, err %v", got.Windows["serpentine"], want.Windows["serpentine"], err)
			}
			if !reflect.DeepEqual(fault.Trains[0].Boards, []BoardObservation{row}) {
				t.Fatal("diagnostics modified")
			}
			// A later clean poll must not inherit the impossible report.
			fresh := req
			fresh.Epoch = n + 45
			ref, err := newCW31(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = ref.predict(ctx, req); err != nil {
				t.Fatal(err)
			}
			a, err := ref.predict(ctx, fresh)
			if err != nil {
				t.Fatal(err)
			}
			b, err := other.predict(ctx, fresh)
			if err != nil || !reflect.DeepEqual(a, b) {
				t.Fatalf("future board poisoned later issue: %v", err)
			}
		})
	}
}
