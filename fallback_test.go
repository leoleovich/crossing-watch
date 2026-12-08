package main

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"
)

func TestCachedForecastExpiresAtOriginalAgeAndRecovers(t *testing.T) {
	n := time.Now().Unix()
	last := Snapshot{
		Fetched: n - 234, Mode: "degraded", Version: version, Crossings: crossings,
		Windows: map[string][]Window{"lansdowne": {{Start: n - 12, End: n + 34}}},
		Reasons: []Reason{{"prior", "Original forecast", 0}},
	}
	unavailable := Snapshot{Fetched: n - 9, Mode: "unavailable", Version: version, Crossings: crossings}
	s := &Store{snap: unavailable, lastUsable: last, diag: DiagnosticSnapshot{Fetched: n - 9, Mode: "unavailable", Version: version}}
	w := httptest.NewRecorder()
	s.handler().ServeHTTP(w, httptest.NewRequest("GET", "/api/forecast", nil))
	var got Snapshot
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || got.Mode != "cached" ||
		got.Fetched != last.Fetched || len(got.Windows["lansdowne"]) != 1 || len(last.Reasons) != 1 {
		t.Fatalf("forecast was discarded, refreshed, or mutated: %+v, %v", got, err)
	}
	w = httptest.NewRecorder()
	s.handler().ServeHTTP(w, httptest.NewRequest("GET", "/api/debug?view=bundle", nil))
	var diagnostic struct {
		Mode, SnapshotMode string
		Forecast           Snapshot
	}
	if err := json.Unmarshal(w.Body.Bytes(), &diagnostic); err != nil || diagnostic.Mode != "unavailable" ||
		diagnostic.SnapshotMode != "cached" || diagnostic.Forecast.Fetched != last.Fetched {
		t.Fatalf("cache hid the outage in diagnostics: %+v, %v", diagnostic, err)
	}
	if got := forecastForDisplay(unavailable, last, last.Fetched+forecastFallbackMaxAge); got.Mode != "unavailable" || len(got.Windows) != 0 {
		t.Fatal("expired forecast served", got)
	}
	if got := forecastForDisplay(unavailable, Snapshot{}, n); got.Mode != "unavailable" {
		t.Fatal("startup outage invented a forecast", got)
	}
	recovered := Snapshot{Fetched: n, Mode: "live"}
	if got := forecastForDisplay(recovered, last, n); got.Fetched != n || got.Mode != "live" {
		t.Fatal("recovered forecast replaced by cache", got)
	}
}

func TestSlowOrMostlyMissingPollRetainsOriginalForecastButHealthyPartialWins(t *testing.T) {
	const n int64 = 123456
	old := Snapshot{Mode: "live", Fetched: n - 170, Windows: map[string][]Window{"serpentine": {{Start: n + 20, End: n + 80}}}}
	sparse := Snapshot{Mode: "partial", Fetched: n - 1, Boards: []string{"LDWNE"}}
	if got := forecastForDisplay(sparse, old, n); got.Mode != "cached" || got.Fetched != old.Fetched || len(got.Windows["serpentine"]) != 1 {
		t.Fatal(got)
	}
	sparse.Stats.CurrentFeed = true
	if got := forecastForDisplay(sparse, old, n); got.Mode != "partial" || got.Fetched != sparse.Fetched {
		t.Fatal(got)
	}
	if got := forecastForDisplay(old, old, n); got.Mode != "cached" || got.Fetched != old.Fetched {
		t.Fatal(got)
	}
	if got := forecastForDisplay(old, old, old.Fetched+300); got.Mode != "unavailable" || len(got.Windows) != 0 {
		t.Fatal(got)
	}
}

func TestPollRetriesBackOffAtTheUsualCadence(t *testing.T) {
	for n, want := range []time.Duration{45, 8, 15, 30, 45, 45} {
		if got := retryPollDelay(45*time.Second, n); got != want*time.Second {
			t.Fatalf("failure count %d: %s", n, got)
		}
	}
}
