package main

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
)

func TestTimingHintTracksNewEstimatesAndHoldsWithoutSliding(t *testing.T) {
	s := new(Store)
	const n = int64(10000)
	id := "serpentine"
	known := map[string][]Train{id: {{ID: "one", ETA: n + 180, Uncertainty: 60}}}
	conflict := map[string][]string{id: {"one", "never-timed"}}
	if hints := s.rememberTiming(known, nil, nil, nil, n); len(hints) != 0 {
		t.Fatal(hints)
	}
	first := s.rememberTiming(nil, conflict, nil, nil, n+45)[id]
	if len(first) != 2 || first[0] != (TimingHint{ID: "one", Start: n + 120, End: n + 240}) {
		t.Fatal(first)
	}
	if got := s.rememberTiming(nil, conflict, nil, nil, n+90)[id]; len(got) != 2 || got[0] != first[0] {
		t.Fatal(got)
	}
	if got := s.rememberTiming(nil, conflict, nil, nil, n+120)[id]; len(got) != 2 || got[0] != first[0] || got[1].Start != 0 {
		t.Fatal(got)
	}
	known[id][0].ETA = n + 240
	updated := s.rememberTiming(known, conflict, nil, nil, n+121)[id]
	if len(updated) != 2 || updated[0].Start != n+180 {
		t.Fatal(updated)
	}
	if got := s.rememberTiming(nil, nil, nil, nil, n+122); len(got) != 0 || len(s.timingCache) != 0 {
		t.Fatal(got)
	}
}

func TestForecastAPIServesHintsSeparatelyFromDelayWindows(t *testing.T) {
	s := &Store{snap: Snapshot{TimingPending: map[string][]TimingHint{"serpentine": {{ID: "one", Start: 1010, End: 1110}}}}}
	w := httptest.NewRecorder()
	s.handler().ServeHTTP(w, httptest.NewRequest("GET", "/api/forecast", nil))
	var got Snapshot
	if err := json.Unmarshal(w.Body.Bytes(), &got); w.Code != 200 || err != nil || len(got.Windows) != 0 || len(got.TimingPending["serpentine"]) != 1 {
		t.Fatalf("%d: %+v, %v", w.Code, got, err)
	}
}

func TestPendingStationRequiresRecentConfirmedMovement(t *testing.T) {
	s := new(Store)
	const n = int64(10000)
	conflicts := map[string][]string{"serpentine": {"one", "two"}}
	tracked := map[string]*TrackedTrain{
		"one": {LastLocation: "LDWNE", LastEvent: n - 20, PositionKnown: true},
		"two": {LastLocation: "SMONT", LastEvent: n - 400, PositionKnown: true},
	}
	got := s.rememberTiming(nil, conflicts, tracked, nil, n)["serpentine"]
	if len(got) != 2 || got[0] != (TimingHint{ID: "one", Station: "LDWNE"}) || got[1].Station != "" {
		t.Fatal(got)
	}
}

func TestPendingProjectionNeedsEvidenceOnBothSides(t *testing.T) {
	const n = int64(10000)
	plan := []ForecastStop{
		{Code: "LDWNE", BaseD: n + 60, PublishedD: true},
		{Code: "SMONT", BaseA: n + 120, PublishedA: true},
	}
	ref, ok := projectPendingTiming(plan, crossings[1].Km, "S", n)
	if !ok || ref.eta <= n+60 || ref.eta >= n+120 {
		t.Fatalf("%+v %v", ref, ok)
	}
	plan[0].PublishedD = false
	if _, ok := projectPendingTiming(plan, crossings[1].Km, "S", n); ok {
		t.Fatal("scheduled-only departure is not a projection anchor")
	}
}
