package app

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func syntheticResumeRequest(n int64) cw31Request {
	// All timestamps are fabricated for this test; no witness records.
	id := "E818|14 Dec 2026"
	train := TrainDiagnostic{ID: id, Code: "E818", Direction: "N", Kind: "DART", CurrentStatus: "R",
		LastDetail: n, LastCurrent: n, ReportedLat: 53.32,
		Stops: []Stop{
			{Code: "SIDNY", Kind: "S", Order: 1, Arrival: n - 30, Departure: n - 5, ScheduledA: n - 60, ScheduledD: n - 30},
			{Code: "SMONT", Kind: "S", Order: 2, ScheduledA: n + 90, ScheduledD: n + 120},
			{Code: "LDWNE", Kind: "S", Order: 3, ScheduledA: n + 215, ScheduledD: n + 245},
			{Code: "GCDK", Kind: "S", Order: 4, ScheduledA: n + 335, ScheduledD: n + 365},
			{Code: "PERSE", Kind: "S", Order: 5, ScheduledA: n + 460, ScheduledD: n + 490},
		},
	}
	route := append([]Stop(nil), train.Stops...)
	for i := range route {
		route[i].Arrival, route[i].Departure = 0, 0
	}
	return cw31Request{Epoch: n, Available: true, Trains: []TrainDiagnostic{train}, Routes: map[string][]Stop{id: route}}
}

func TestForecastResumeRoundTripAndFileMode(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "state")
	n := time.Date(2026, 12, 14, 11, 0, 0, 0, time.UTC).Unix()
	before, err := newCW31(ctx)
	if err != nil {
		t.Fatal(err)
	}
	before.resume = forecastResume{path: path, build: "test"}
	req := syntheticResumeRequest(n)
	initial, err := before.predict(ctx, req)
	if err != nil || !initial.Available {
		t.Fatalf("first: %v, %v", initial.Available, err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("state permission: %v %v", info, err)
	}
	clone, err := newCW31(ctx)
	if err != nil {
		t.Fatal(err)
	}
	clone.resume = forecastResume{path: path, build: "test"}
	// Restore only when the first real successful poll reaches the new engine.
	req.Epoch = n + 45
	req.Trains[0].LastCurrent = n + 45
	want, err := before.predict(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	// before persisted n+45; use the original n checkpoint for the clone.
	req0 := syntheticResumeRequest(n)
	source, err := newCW31(ctx)
	if err != nil {
		t.Fatal(err)
	}
	source.resume = forecastResume{path: path, build: "test"}
	if _, err = source.predict(ctx, req0); err != nil {
		t.Fatal(err)
	}
	_, offset := time.Unix(req.Epoch, 0).In(dublin).Zone()
	if !clone.tryResume(req.Epoch, offset) {
		t.Fatal("fresh same-build checkpoint did not restore")
	}
	got, err := clone.predict(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(want, got) {
		t.Fatalf("warm restart differs from continuous forecast: got %+v want %+v", got, want)
	}
}

func TestForecastResumeDoesNotMaskFeedUnavailable(t *testing.T) {
	ctx := context.Background()
	n := time.Date(2026, 12, 14, 11, 0, 0, 0, time.UTC).Unix()
	f, err := newCW31(ctx)
	if err != nil {
		t.Fatal(err)
	}
	f.resume = forecastResume{path: filepath.Join(t.TempDir(), "state"), build: "test"}
	if _, err = f.predict(ctx, syntheticResumeRequest(n)); err != nil {
		t.Fatal(err)
	}
	clone, err := newCW31(ctx)
	if err != nil {
		t.Fatal(err)
	}
	clone.resume = f.resume
	clone.resume.attempted = false
	got, err := clone.predict(ctx, cw31Request{Epoch: n + 45, Available: false})
	if err != nil || got.Available || len(got.Windows) > 0 {
		t.Fatalf("stale forecast served: %+v %v", got, err)
	}
}

func TestForecastResumeRejectsCorruptOrWrongBuild(t *testing.T) {
	ctx := context.Background()
	n := time.Date(2026, 12, 14, 11, 0, 0, 0, time.UTC).Unix()
	for _, data := range []string{"not-a-checkpoint", "other-build\nmalformed", "test\nmalformed"} {
		t.Run(data, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "state")
			if err := os.WriteFile(path, []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
			f, err := newCW31(ctx)
			if err != nil {
				t.Fatal(err)
			}
			f.resume = forecastResume{path: path, build: "test"}
			got, err := f.predict(ctx, syntheticResumeRequest(n))
			if err != nil || !got.Available {
				t.Fatalf("invalid cache prevented first real forecast: %v", err)
			}
		})
	}
}

func TestForecastResumeRejectsStaleFutureAndWrongOffset(t *testing.T) {
	ctx := context.Background()
	n := time.Date(2026, 12, 14, 11, 0, 0, 0, time.UTC).Unix()
	path := filepath.Join(t.TempDir(), "state")
	f, err := newCW31(ctx)
	if err != nil {
		t.Fatal(err)
	}
	f.resume = forecastResume{path: path, build: "test"}
	if _, err = f.predict(ctx, syntheticResumeRequest(n)); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		epoch  int64
		offset int
	}{
		{n - 1, 0}, {n, 0}, {n + 301, 0}, {n + 45, 3600},
	} {
		f, err := newCW31(ctx)
		if err != nil {
			t.Fatal(err)
		}
		f.resume = forecastResume{path: path, build: "test"}
		if f.tryResume(tc.epoch, tc.offset) {
			t.Fatalf("invalid cache accepted %+v", tc)
		}
	}
}

func TestForecastResumeBuildChangeRestoresSourceEvidence(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "state")
	n := time.Date(2026, 12, 14, 11, 0, 0, 0, time.UTC).Unix()
	before, err := newCW31(ctx)
	if err != nil {
		t.Fatal(err)
	}
	before.resume = forecastResume{path: path, build: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}
	if _, err = before.predict(ctx, syntheticResumeRequest(n)); err != nil {
		t.Fatal(err)
	}
	after, err := newCW31(ctx)
	if err != nil {
		t.Fatal(err)
	}
	after.resume = forecastResume{path: path, build: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"}
	if !after.tryResume(n+45, 0) {
		t.Fatal("compatible prior-build public train evidence was not restored")
	}
	req := syntheticResumeRequest(n)
	req.Epoch = n + 45
	result, err := after.predict(ctx, req)
	if err != nil || !result.Available {
		t.Fatalf("current forecast unavailable after restore: %v", err)
	}
}
