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
