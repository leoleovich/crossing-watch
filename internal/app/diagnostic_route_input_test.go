package app

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestDebugBundleIncludesExactDatedForecastInputOnly(t *testing.T) {
	now := time.Now().Unix()
	prior, today := "E000|11 Dec 2026", "E000|12 Dec 2026"
	req := cw31Request{Epoch: now, Available: false, Routes: map[string][]Stop{prior: {{Code: "SIDNY", Order: 1, Kind: "O", ScheduledD: now + 60, Departure: 123}}, today: {{Code: "LDWNE", Order: 1, Kind: "T", ScheduledA: now + 90, Arrival: 456}}}, Cancelled: []string{"E001|12 Dec 2026"}}
	input := forecastInputDiagnostic(req)
	// Snapshot is independent and schedule-only even if a caller accidentally supplied actual stamps.
	req.Routes[prior][0].ScheduledD = 1
	req.Cancelled[0] = "mutated"
	delete(req.Routes, today)
	s := &Store{diag: DiagnosticSnapshot{Version: version, Fetched: now, Mode: "unavailable", ForecastInput: input}, snap: Snapshot{Fetched: now, Mode: "unavailable", Version: version}}
	for _, path := range []string{"/api/debug", "/api/debug?view=trains", "/api/debug?view=forecast"} {
		w := httptest.NewRecorder()
		s.debugHandler(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 200 || strings.Contains(w.Body.String(), "forecastInput") {
			t.Fatalf("unexpected forecast input in %s", path)
		}
	}
	w := httptest.NewRecorder()
	s.debugHandler(w, httptest.NewRequest("GET", "/api/debug?view=bundle", nil))
	if w.Code != 200 {
		t.Fatal(w.Code)
	}
	var got struct {
		ForecastInput struct {
			Epoch     int64
			Available bool
			Routes    map[string][]Stop
			Cancelled []string
		}
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	f := got.ForecastInput
	want := map[string][]Stop{prior: {{Code: "SIDNY", Order: 1, Kind: "O", ScheduledD: now + 60}}, today: {{Code: "LDWNE", Order: 1, Kind: "T", ScheduledA: now + 90}}}
	if f.Epoch != now || f.Available || !reflect.DeepEqual(f.Routes, want) || !reflect.DeepEqual(f.Cancelled, []string{"E001|12 Dec 2026"}) {
		t.Fatalf("wrong model input: %+v", f)
	}
}

func TestForecastInputBundleReplayMatchesNativeForecast(t *testing.T) {
	t.Setenv("CW_STATE_FILE", "-")
	ctx := context.Background()
	n := time.Date(2026, 12, 14, 11, 0, 0, 0, time.UTC).Unix()
	id := "E818|14 Dec 2026"
	row := TrainDiagnostic{ID: id, Code: "E818", Direction: "N", Kind: "DART", CurrentStatus: "R", LastCurrent: n, LastDetail: n, Stops: []Stop{
		{Code: "SIDNY", Order: 1, Kind: "S", Arrival: n - 30, Departure: n - 5, ScheduledA: n - 60, ScheduledD: n - 30},
		{Code: "SMONT", Order: 2, Kind: "S", ScheduledA: n + 90, ScheduledD: n + 120},
		{Code: "LDWNE", Order: 3, Kind: "S", ScheduledA: n + 215, ScheduledD: n + 245},
		{Code: "GCDK", Order: 4, Kind: "T", ScheduledA: n + 335},
	}}
	route := append([]Stop(nil), row.Stops...)
	for i := range route {
		route[i].Arrival, route[i].Departure = 0, 0
	}
	req := cw31Request{Epoch: n, Available: true, Trains: []TrainDiagnostic{row}, Routes: map[string][]Stop{id: route}, Cancelled: []string{"E000|14 Dec 2026"}}
	engine, err := newCW31(ctx)
	if err != nil {
		t.Fatal(err)
	}
	expected, err := engine.predict(ctx, req)
	if err != nil || !expected.Available || len(expected.Windows["serpentine"]) == 0 {
		t.Fatalf("fixture lacked forecast: %v", err)
	}
	s := &Store{diag: DiagnosticSnapshot{Version: version, Fetched: n, Mode: "live", Trains: req.Trains, ForecastInput: forecastInputDiagnostic(req)}, snap: Snapshot{Fetched: n, Mode: "live", Version: version, Windows: expected.Windows}}
	w := httptest.NewRecorder()
	s.debugHandler(w, httptest.NewRequest("GET", "/api/debug?view=bundle", nil))
	if w.Code != 200 {
		t.Fatal(w.Code)
	}
	var bundle struct {
		Trains        []TrainDiagnostic
		ForecastInput struct {
			Epoch     int64
			Available bool
			Routes    map[string][]Stop
			Cancelled []string
		}
	}
	if err := json.Unmarshal(w.Body.Bytes(), &bundle); err != nil {
		t.Fatal(err)
	}
	in := bundle.ForecastInput
	replay, err := newCW31(ctx)
	if err != nil {
		t.Fatal(err)
	}
	actual, err := replay.predict(ctx, cw31Request{Epoch: in.Epoch, Available: in.Available, Trains: bundle.Trains, Routes: in.Routes, Cancelled: in.Cancelled})
	if err != nil || !reflect.DeepEqual(actual, expected) {
		t.Fatalf("round-trip replay changed forecast: %v", err)
	}
}
