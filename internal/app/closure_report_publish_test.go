package app

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
)

func TestRecentEstimateIndependentOfEarlierChartVisit(t *testing.T) {
	const n int64 = 1796742000
	for _, firstRead := range []string{"", "/api/forecast", "/api/debug?view=bundle"} {
		t.Run(firstRead, func(t *testing.T) {
			clock := n
			s := &Store{reports: newClosureReports(), clock: func() int64 { return clock }}
			live := Snapshot{Mode: "live", ForecastModel: "cw3.1", Fetched: n, Windows: map[string][]Window{"serpentine": {{Start: n + 10, End: n + 80, Trains: []Train{{ID: "synthetic-service"}}}}}}
			s.publishSnapshot(live, DiagnosticSnapshot{Fetched: n, Mode: "live", Version: version})
			if firstRead != "" {
				w := httptest.NewRecorder()
				s.handler().ServeHTTP(w, httptest.NewRequest("GET", firstRead, nil))
				if w.Code != 200 {
					t.Fatal(w.Code)
				}
			}
			clock = n + 85
			s.publishSnapshot(Snapshot{Mode: "live", ForecastModel: "cw3.1", Fetched: clock, Windows: map[string][]Window{}}, DiagnosticSnapshot{Fetched: clock, Mode: "live", Version: version})
			w := httptest.NewRecorder()
			s.handler().ServeHTTP(w, httptest.NewRequest("GET", "/api/forecast", nil))
			var got Snapshot
			if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &got) != nil {
				t.Fatal(w.Code)
			}
			e := got.RecentClosures["serpentine"]
			if len(e.ID) != 32 || e.Start != n+10 || e.End != n+80 {
				t.Fatal("eligible recent estimate depended on earlier chart visit", e)
			}
			if len(got.Windows) != 0 {
				t.Fatal("report history changed forecast windows")
			}
			for _, p := range s.reports.known {
				if p.ID == e.ID && p.issued != n {
					t.Fatal("publication clock renewed", p.issued)
				}
			}
			clock = n + 200
			w = httptest.NewRecorder()
			s.handler().ServeHTTP(w, httptest.NewRequest("GET", "/api/forecast", nil))
			got = Snapshot{}
			if json.Unmarshal(w.Body.Bytes(), &got) != nil || len(got.RecentClosures) != 0 {
				t.Fatal("display age extended by publication")
			}
		})
	}
}

func TestPollReportSeedingPreservesEligibilityAndCapacity(t *testing.T) {
	const n int64 = 1796742000
	reports := newClosureReports()
	s := &Store{reports: reports, clock: func() int64 { return n }}
	live := Snapshot{Mode: "live", ForecastModel: "cw3.1", Fetched: n, Windows: map[string][]Window{
		"serpentine": {{Start: n + 10, End: n + 80, Trains: []Train{{ID: "valid"}}}},
		"lansdowne":  {{Start: n + 10, End: n + 90, Trains: []Train{{ID: "ambiguous-one"}}}, {Start: n + 85, End: n + 150, Trains: []Train{{ID: "ambiguous-two"}}}},
		"sandymount": {{Start: n + 10, End: n + 80, GateForecastUnavailable: true, CandidateTrains: []Train{{ID: "no"}}}},
		"sydney":     {{Start: n + 10, End: n + 80, Trains: []Train{{ID: ""}}}},
		"merrion":    {{Start: n + 301, End: n + 400, Trains: []Train{{ID: "too-far"}}}},
	}}
	s.publishSnapshot(live, DiagnosticSnapshot{Fetched: n, Mode: "live"})
	if len(reports.known) != 1 || reports.known["serpentine:valid"].issued != n {
		t.Fatal("poll seeded an ineligible or unissued estimate", len(reports.known))
	}
	if len(s.snap.RecentClosures) != 0 {
		t.Fatal("mutated published forecast")
	}
	// The table remains bounded when no handler is called.
	for i := 0; i < 600; i++ {
		w := Snapshot{Mode: "live", Fetched: n + 1, Windows: map[string][]Window{"serpentine": {{Start: n + 20, End: n + 90, Trains: []Train{{ID: fmt.Sprintf("synthetic-%d", i)}}}}}}
		reports.remember(w, n+1)
	}
	if len(reports.known) != 512 {
		t.Fatalf("unexpected estimate cap %d", len(reports.known))
	}
	reports.remember(Snapshot{Mode: "unavailable", Fetched: n + 1000}, n+1000)
	if len(reports.known) != 0 {
		t.Fatal("estimate history never expires")
	}
}

func TestPollReportSeedingOnlyAcceptsDisplayableForecast(t *testing.T) {
	const n int64 = 1796742000
	s := &Store{reports: newClosureReports()}
	initial := Snapshot{Mode: "live", ForecastModel: "cw3.1", Fetched: n, Windows: map[string][]Window{"serpentine": {{Start: n + 10, End: n + 80, Trains: []Train{{ID: "first"}}}}}}
	s.publishSnapshot(initial, DiagnosticSnapshot{Fetched: n, Mode: "live"})
	first := s.reports.known["serpentine:first"]
	same := initial
	same.Fetched = n + 45
	s.publishSnapshot(same, DiagnosticSnapshot{Fetched: n + 45, Mode: "live"})
	if s.reports.known["serpentine:first"] != first {
		t.Fatal("republishing unchanged geometry renewed the token or issue")
	}
	// Sparse primary output would be cached previous, not the new proposed window.
	partial := Snapshot{Mode: "partial", Fetched: n + 60, Boards: []string{"LDWNE"}, Windows: map[string][]Window{"serpentine": {{Start: n + 65, End: n + 140, Trains: []Train{{ID: "not-displayed"}}}}}}
	s.publishSnapshot(partial, DiagnosticSnapshot{Fetched: n + 60, Mode: "partial"})
	if _, ok := s.reports.known["serpentine:not-displayed"]; ok {
		t.Fatal("cached replacement was recorded as published estimate")
	}
	down := Snapshot{Mode: "unavailable", ForecastModel: "cw3.1", Fetched: n + 65, Windows: map[string][]Window{"serpentine": {{Start: n + 70, End: n + 150, Trains: []Train{{ID: "unavailable"}}}}}}
	s.publishSnapshot(down, DiagnosticSnapshot{Fetched: n + 65, Mode: "unavailable"})
	if _, ok := s.reports.known["serpentine:unavailable"]; ok {
		t.Fatal("unavailable window became reportable")
	}
	if len(s.reports.known) != 1 {
		t.Fatal("unexpected estimate count", len(s.reports.known))
	}
}

func TestConcurrentReportPublicationAndReads(t *testing.T) {
	const n int64 = 1796742000
	var clock atomic.Int64
	clock.Store(n)
	s := &Store{reports: newClosureReports(), clock: clock.Load}
	var wg sync.WaitGroup
	wg.Add(5)
	for i := 0; i < 4; i++ {
		go func() {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				w := httptest.NewRecorder()
				s.handler().ServeHTTP(w, httptest.NewRequest("GET", "/api/forecast", nil))
				if w.Code != 200 {
					t.Errorf("forecast GET %d", w.Code)
				}
			}
		}()
	}
	go func() {
		defer wg.Done()
		for i := 0; i < 100; i++ {
			at := n + int64(i)*45
			clock.Store(at)
			s.publishSnapshot(Snapshot{Mode: "live", ForecastModel: "cw3.1", Fetched: at, Windows: map[string][]Window{"serpentine": {{Start: at + 10, End: at + 80, Trains: []Train{{ID: fmt.Sprintf("synthetic-%d", i)}}}}}}, DiagnosticSnapshot{Fetched: at, Mode: "live"})
		}
	}()
	wg.Wait()
	if len(s.reports.known) > 512 {
		t.Fatal("estimate table exceeded cap")
	}
}

func BenchmarkRememberPublishedEstimates(b *testing.B) {
	const n int64 = 1796742000
	reports := newClosureReports()
	windows := map[string][]Window{}
	for _, c := range []string{"lansdowne", "serpentine", "sandymount", "sydney", "merrion"} {
		for i := 0; i < 8; i++ {
			windows[c] = append(windows[c], Window{Start: n + int64(i)*240, End: n + int64(i)*240 + 120, Trains: []Train{{ID: fmt.Sprintf("synthetic-%d", i)}}})
		}
	}
	snap := Snapshot{Mode: "live", Fetched: n, Windows: windows}
	reports.remember(snap, n)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		reports.remember(snap, n+5)
	}
}
