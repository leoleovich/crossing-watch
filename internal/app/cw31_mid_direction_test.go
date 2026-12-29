package app

import (
	"context"
	"reflect"
	"testing"
	"time"
)

// Synthetic simultaneous opposing services. A single missing direction field
// in the second poll must not blank the entire valid road forecast.
func syntheticOpposingDirectionRequest(n int64) cw31Request {
	req := syntheticResumeRequest(n)
	req.Trains[0].Origin, req.Trains[0].Destination = "Bray", "Howth"
	s := TrainDiagnostic{ID: "E203|14 Dec 2026", Code: "E203", Direction: "S", Origin: "Howth", Destination: "Bray", Kind: "DART", CurrentStatus: "R", LastDetail: n, LastCurrent: n, ReportedLat: 53.34,
		Stops: []Stop{
			{Code: "PERSE", Kind: "S", Order: 1, Arrival: n - 130, Departure: n - 105, ScheduledA: n - 150, ScheduledD: n - 120},
			{Code: "GCDK", Kind: "S", Order: 2, Arrival: n - 30, Departure: n - 5, ScheduledA: n - 60, ScheduledD: n - 30},
			{Code: "LDWNE", Kind: "S", Order: 3, ScheduledA: n + 90, ScheduledD: n + 120},
			{Code: "SMONT", Kind: "S", Order: 4, ScheduledA: n + 215, ScheduledD: n + 245},
			{Code: "SIDNY", Kind: "S", Order: 5, ScheduledA: n + 335, ScheduledD: n + 365},
		}}
	r := append([]Stop(nil), s.Stops...)
	for i := range r {
		r[i].Arrival, r[i].Departure = 0, 0
	}
	req.Routes[s.ID] = r
	req.Trains = append(req.Trains, s)
	return req
}

func TestCW31RetainsCorroboratedDirectionInMissingField(t *testing.T) {
	ctx := context.Background()
	f, err := newCW31(ctx)
	if err != nil {
		t.Fatal(err)
	}
	control, err := newCW31(ctx)
	if err != nil {
		t.Fatal(err)
	}
	n := time.Date(2026, 12, 14, 11, 0, 0, 0, time.UTC).Unix()
	req := syntheticOpposingDirectionRequest(n)
	first, err := f.predict(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	joined := false
	for _, w := range first.Windows["serpentine"] {
		if len(w.Trains) == 2 {
			joined = true
		}
	}
	if !joined {
		t.Fatalf("fixture must have a joined opposing cycle: %+v", first.Windows["serpentine"])
	}
	if _, err = control.predict(ctx, req); err != nil {
		t.Fatal(err)
	}
	req.Epoch = n + 45
	for i := range req.Trains {
		req.Trains[i].LastCurrent = n + 45
		req.Trains[i].LastDetail = n + 45
	}
	want, err := control.predict(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	req.Trains[1].Direction = ""
	got, err := f.predict(ctx, req)
	if err != nil {
		t.Fatalf("one missing direction field blanked forecast: %v", err)
	}
	if !reflect.DeepEqual(want, got) {
		t.Fatalf("restored direction changed forecast: got %+v want %+v", got.Windows["serpentine"], want.Windows["serpentine"])
	}
	if req.Trains[1].Direction != "" {
		t.Fatal("provider snapshot modified")
	}
}

func TestCW31ResolvedDirectionProvenance(t *testing.T) {
	n := int64(1000)
	req := cw31Request{Epoch: n, Available: true, Trains: []TrainDiagnostic{{ID: "known", Direction: ""}, {ID: "explicit", Direction: "S"}}}
	v := cw31Response{Epoch: n, Available: true, Windows: map[string][]Window{}}
	for _, c := range crossings {
		v.Windows[c.ID] = []Window{}
	}
	v.Windows["serpentine"] = []Window{{Start: n, End: n + 120, NominalCount: 1, Trains: []Train{{ID: "known", Direction: "N"}}}}
	if err := validateCW31WithDirections(v, req, nil, map[string]string{"known": "N"}); err != nil {
		t.Fatal(err)
	}
	for _, proof := range []map[string]string{{"known": "S"}, {"known": ""}, {"missing": "N"}, {"explicit": "N"}} {
		if err := validateCW31WithDirections(v, req, nil, proof); err == nil {
			t.Fatalf("invalid proof accepted: %v", proof)
		}
	}
}
