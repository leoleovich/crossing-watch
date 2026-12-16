package app

import (
	"context"
	"testing"
	"time"
)

func TestCW31NativeFeedOutageAndLive(t *testing.T) {
	// No executables are on PATH; forecasts must run inside this process.
	t.Setenv("PATH", t.TempDir())
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	f, err := newCW31(ctx)
	if err != nil {
		t.Fatal(err)
	}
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

func TestCW31CycleContract(t *testing.T) {
	n := time.Now().Unix()
	in := cw31Request{Epoch: n, Available: true, Trains: []TrainDiagnostic{
		{ID: "one", Direction: "N"}, {ID: "two", Direction: "S"}, {ID: "three", Direction: "N"},
	}}
	ws := map[string][]Window{}
	for _, c := range crossings {
		ws[c.ID] = nil
	}
	out := cw31Response{Available: true, Windows: ws}
	one := Train{ID: "one", Direction: "N"}
	two := Train{ID: "two", Direction: "S"}
	three := Train{ID: "three", Direction: "N"}
	win := func(a, b int64, trains ...Train) Window {
		return Window{Start: n + a, End: n + b, NominalCount: len(trains), Trains: trains}
	}
	for _, tc := range []struct {
		name    string
		windows []Window
		valid   bool
	}{
		{"opposing", []Window{win(0, 100, one, two)}, true},
		{"same direction", []Window{win(0, 100, one, three)}, false},
		{"triple", []Window{win(0, 100, one, two, three)}, false},
		{"touching", []Window{win(0, 100, one, two), win(100, 200, three)}, false},
		{"19 second gap", []Window{win(0, 100, one, two), win(119, 200, three)}, false},
		{"20 second gap", []Window{win(0, 100, one, two), win(120, 200, three)}, true},
		{"unavailable retains members", []Window{{Start: n, End: n + 100, GateForecastUnavailable: true, CandidateTrains: []Train{one, two, three}}}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ws["serpentine"] = tc.windows
			if err := validateCW31(out, in); (err == nil) != tc.valid {
				t.Fatalf("valid=%v with error %v", tc.valid, err)
			}
		})
	}
}

func TestDropoutValidatorAllowsOnlyAuthorizedIdentityAndDirection(t *testing.T) {
	n := int64(10000)
	in := cw31Request{Epoch: n, Available: true, Trains: []TrainDiagnostic{{ID: "real", Direction: "N"}}}
	out := cw31Response{Available: true, Windows: map[string][]Window{}}
	for _, c := range crossings {
		out.Windows[c.ID] = nil
	}
	out.Windows["lansdowne"] = []Window{{Start: n + 60, End: n + 150, NominalCount: 1,
		Trains: []Train{{ID: "carried", Direction: "S", ETA: n + 120}}}}
	if validateCW31(out, in) == nil || validateCW31WithCarry(out, in, map[string]string{"carried": "N"}) == nil {
		t.Fatal("accepted unknown or wrong-direction carried train")
	}
	if err := validateCW31WithCarry(out, in, map[string]string{"carried": "S"}); err != nil {
		t.Fatalf("rejected permitted carried identity: %v", err)
	}
}
