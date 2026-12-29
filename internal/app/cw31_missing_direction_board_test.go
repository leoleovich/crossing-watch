package app

import (
	"context"
	"reflect"
	"testing"
	"time"
)

// Synthetic feed loss of both direction and movement detail. Current
// board+position agree on the previously identified service.
func TestCW31RetainsDirectionWhenDetailAlsoDisappears(t *testing.T) {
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
	if _, err = f.predict(ctx, req); err != nil {
		t.Fatal(err)
	}
	if _, err = control.predict(ctx, req); err != nil {
		t.Fatal(err)
	}
	req.Epoch = n + 45
	for i := range req.Trains {
		req.Trains[i].LastCurrent = n + 45
		req.Trains[i].LastDetail = n + 45
	}
	tr := &req.Trains[1]
	tr.LastDetail = 0
	tr.Stops = nil
	tr.ReportedLat, tr.ReportedLon = 53.3397, -6.2377
	source := time.Unix(n+35, 0).UTC().Format("2006-01-02T15:04:05")
	tr.Boards = []BoardObservation{
		{Station: "LDWNE", Seen: n + 40, SourceTime: source, LastLocation: "Departed Grand Canal Dock", ExpectedArrival: n + 90},
		{Station: "SMONT", Seen: n + 40, SourceTime: source, LastLocation: "Departed Grand Canal Dock", ExpectedArrival: n + 215},
	}
	want, err := control.predict(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	joined := false
	for _, w := range want.Windows["serpentine"] {
		if len(w.Trains) == 2 {
			joined = true
		}
	}
	if !joined {
		t.Fatalf("fixture must retain a joined opposing cycle: %+v", want.Windows["serpentine"])
	}
	req.Trains[1].Direction = ""
	got, err := f.predict(ctx, req)
	if err != nil {
		t.Fatalf("fresh independent board and position proof did not restore direction: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("restored direction changed forecast: got %+v want %+v", got.Windows["serpentine"], want.Windows["serpentine"])
	}
	if req.Trains[1].Direction != "" || req.Trains[1].LastDetail != 0 {
		t.Fatal("provider snapshot modified")
	}
}
