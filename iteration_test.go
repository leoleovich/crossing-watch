package main

import (
	"fmt"
	"reflect"
	"testing"
)

// Repeat the failure mode seen in production: a service is still advertised
// after an old exit event. It must not lose its movement or validation state.
func TestAdvertisedExitRetainedAcross60Polls(t *testing.T) {
	q := NewTracker()
	n := int64(10000)
	x := tr(q, "E224", "S", n, Stop{Code: "DLERY", Order: 8, Arrival: n - 350, Departure: n - 320})
	row := Row{Code: x.Code, Date: x.Date, Direction: "Southbound", Station: "DLERY", A: n + 600, D: n + 660}
	for i := 0; i < 60; i++ {
		now := n + int64(i)*45
		q.evict(now)
		row.A = now + 600
		row.D = now + 660
		q.reconcileBoards([]Row{row}, []string{"DLERY"}, now)
		if q.Trains[x.ID] != x || q.Stats.Evicted != 0 {
			t.Fatalf("churn at poll %d", i)
		}
		_, _ = q.predictions(now)
	}
	q.evict(n + 59*45 + retention + 1)
	if len(q.Trains) != 0 || q.Stats.Evicted != 1 {
		t.Fatal(q.Stats)
	}
}

func TestSyntheticRepeatedPollsNoRediscovery(t *testing.T) {
	b, q := loadReplay(t)
	n := b.Forecast.Fetched
	// Fixture is one point in time; repeat its reported rows, moving their
	// observation clock, not the underlying event times. This is deliberately
	// a frozen-feed stress case, not a historical trajectory.
	rows := []Row{}
	original := map[string]*TrackedTrain{}
	details := map[string][]Stop{}
	for id, x := range q.Trains {
		original[id] = x
		if len(x.Board) > 0 && len(x.Stops) > 0 {
			details[id] = x.ordered()
		}
		for _, r := range x.Board {
			rows = append(rows, r)
		}
	}
	good := []string{}
	for k := range stations {
		good = append(good, k)
	}
	for i := 0; i < 60; i++ {
		now := n + int64(i)*45
		q.evict(now)
		q.reconcileBoards(rows, good, now)
		for _, x := range q.Trains {
			if x.CurrentStatus == "R" {
				x.LastCurrent = now
				x.LastSeen = now
			}
			if ss := details[x.ID]; len(ss) > 0 {
				q.ingestDetail(x, ss, now)
			}
		}
		ps, st := q.predictions(now)
		if st.Tracked > maxTracked {
			t.Fatal(st)
		}
		for id, x := range q.Trains {
			if old := original[id]; old != nil && len(old.Board) > 0 && x != old {
				t.Fatalf("readvertised train recreated: %s", id)
			}
		}
		for _, c := range crossings {
			seen := map[string]bool{}
			for _, w := range disruptions(c, ps[c.ID], now) {
				if w.End <= w.Start || w.RiskStart > w.Start || w.RiskEnd < w.End || len(w.Trains) > 3 {
					t.Fatal(c.ID, w)
				}
				for _, tr := range w.Trains {
					if seen[tr.ID] {
						t.Fatal("duplicate train", tr.ID)
					}
					seen[tr.ID] = true
				}
			}
		}
	}
	t.Logf("60 polls of a frozen synthetic fixture: %d final trains, %d total evictions (only absent services)", len(q.Trains), q.Stats.Evicted)
}

func TestFreshPublishedArrivalNotDoubleDelayed(t *testing.T) {
	n := int64(10000)
	q := NewTracker()
	x := tr(q, "late", "S", n, Stop{Code: "LDWNE", Order: 1, Arrival: n - 100, Departure: n - 10, ExpectedD: n - 120}, Stop{Code: "SMONT", Order: 2, ExpectedA: n + 110, ExpectedD: n + 140})
	x.updateState(n)
	p := q.plan(x, n)
	if fs(p, "SMONT").A != n+110 {
		t.Fatal(p.Stops)
	}
}
func TestMissingBoardRowsNotForecastFromCache(t *testing.T) {
	n := int64(10000)
	q := NewTracker()
	rows := []Row{{Code: "E1", Direction: "S", Station: "LDWNE", A: n + 50, D: n + 60}, {Code: "E1", Direction: "S", Station: "SMONT", A: n + 170, D: n + 180}}
	q.reconcileBoards(rows, []string{"LDWNE", "SMONT"}, n)
	a, _ := q.predictions(n)
	if len(a["serpentine"]) != 1 {
		t.Fatal(a)
	}
	// Failed board must not be interpreted as a successful empty board.
	q.reconcileBoards(rows[:1], []string{"LDWNE"}, n+45)
	a, _ = q.predictions(n + 45)
	if len(a["serpentine"]) != 1 {
		t.Fatal(a)
	}
	q.reconcileBoards(rows[:1], []string{"LDWNE", "SMONT"}, n+90)
	a, _ = q.predictions(n + 90)
	if len(a["serpentine"]) != 0 {
		t.Fatal(a)
	}
}
func TestMissingExpectationsNotRenewed(t *testing.T) {
	n := int64(10000)
	q := NewTracker()
	x := tr(q, "E1", "S", n, Stop{Code: "LDWNE", Order: 1, Arrival: n - 100, ExpectedD: n + 30})
	q.ingestDetail(x, []Stop{{Code: "LDWNE", Order: 1}}, n+45)
	if x.Stops["LDWNE"].ExpectedD != 0 || x.Stops["LDWNE"].Arrival != n-100 {
		t.Fatal(x.Stops)
	}
}
func TestPairedHorizonValidationNoFutureLeak(t *testing.T) {
	q := NewTracker()
	actual := int64(10000)
	samples := []PredictionSample{{actual - 1220, actual + 120, actual + 180}, {actual - 620, actual + 90, actual + 100}, {actual - 310, actual + 60, actual + 50}, {actual - 180, actual + 20, actual - 40}, {actual - 60, actual - 10, actual - 20}, {actual + 45, actual, actual + 400}}
	q.score(samples, actual)
	want := []HorizonMetric{{60, 1, 10, 20, -10, -20}, {180, 1, 20, 40, 20, -40}, {300, 1, 60, 50, 60, 50}, {600, 1, 90, 100, 90, 100}, {1200, 1, 120, 180, 120, 180}}
	if !reflect.DeepEqual(q.horizonMetrics(), want) || q.Stats.Validated != 1 || q.errorSum != 10 || q.baselineErrorSum != 20 {
		t.Fatal(q.horizonMetrics(), q.Stats)
	}
}
func TestScheduledFallbackNotCountedAsPublished(t *testing.T) {
	n := int64(10000)
	q := NewTracker()
	x := tr(q, "E1", "S", n, Stop{Code: "LDWNE", Order: 1, ScheduledA: n + 60, ScheduledD: n + 90}, Stop{Code: "SMONT", Order: 2, ScheduledA: n + 180, ScheduledD: n + 210})
	q.predictions(n)
	if len(x.Pending) != 0 {
		t.Fatal(x.Pending)
	}
}
func TestPredictionHistoryBoundedAndIdempotent(t *testing.T) {
	var h []PredictionSample
	for i := 0; i < 10000; i++ {
		h = recordPrediction(h, PredictionSample{int64(i) * 30, 0, 0})
	}
	if len(h) > maxPredictionSamples || h[len(h)-1].Issued-h[0].Issued > predictionRetention {
		t.Fatal(len(h))
	}
	again := recordPrediction(h, h[len(h)-1])
	if len(again) != len(h) {
		t.Fatal(len(again))
	}
}
func TestReplayDeterministic(t *testing.T) {
	b, q := loadReplay(t)
	n := b.Forecast.Fetched
	first, _ := q.predictions(n)
	for i := 0; i < 40; i++ {
		next, _ := q.predictions(n)
		for _, c := range crossings {
			if !reflect.DeepEqual(disruptions(c, first[c.ID], n), disruptions(c, next[c.ID], n)) {
				t.Fatal(fmt.Sprintf("nondeterministic crossing %s", c.ID))
			}
		}
	}
}

func TestIncompleteRouteIsNotClear(t *testing.T) {
	n := int64(10000)
	q := NewTracker()
	rows := []Row{{Code: "E1", Direction: "S", Origin: "Howth", Destination: "Bray", Station: "LDWNE", A: n + 50, D: n + 60}, {Code: "E1", Direction: "S", Origin: "Howth", Destination: "Bray", Station: "SMONT", A: n + 170, D: n + 180}}
	q.reconcileBoards(rows, []string{"LDWNE", "SMONT"}, n)
	q.reconcileBoards(rows[:1], []string{"LDWNE", "SMONT"}, n+45)
	p, _ := q.predictions(n + 45)
	id := trainID("E1", "", n)
	if len(p["serpentine"]) != 0 || !hasID(q.CrossingConflicts["serpentine"], id) {
		t.Fatal(p, q.CrossingConflicts)
	}
}
func TestEqualPublishedETAsAreNotInventedHeadway(t *testing.T) {
	n := int64(10000)
	q := NewTracker()
	for _, code := range []string{"A", "B"} {
		tr(q, code, "S", n, Stop{Code: "LDWNE", Order: 1, ExpectedA: n + 60, ExpectedD: n + 90}, Stop{Code: "SMONT", Order: 2, ExpectedA: n + 180, ExpectedD: n + 210})
	}
	p, _ := q.predictions(n)
	v := p["serpentine"]
	if len(v) != 2 || v[0].ETA != v[1].ETA || v[0].Uncertainty < 150 || v[1].Uncertainty < 150 {
		t.Fatal(v)
	}
	w := disruptions(crossings[1], v, n)
	if len(w) != 2 {
		t.Fatal(w)
	}
}
func TestOldHoldWithFreshButExpiredBoardsUnresolved(t *testing.T) {
	n := int64(10000)
	q := NewTracker()
	x := tr(q, "E1", "S", n, Stop{Code: "LDWNE", Order: 1, Arrival: n - 1000, ExpectedD: n - 950}, Stop{Code: "SMONT", Order: 2, ExpectedA: n - 850, ExpectedD: n - 820})
	for _, r := range []Row{{Station: "LDWNE", A: n - 1000, D: n - 950}, {Station: "SMONT", A: n - 850, D: n - 820}} {
		x.Board[r.Station] = r
		x.BoardSeen[r.Station] = n
	}
	x.LastBoard = n
	p, _ := q.predictions(n)
	if len(p["serpentine"]) != 0 || !hasID(q.CrossingConflicts["serpentine"], x.ID) {
		t.Fatal(p, q.CrossingConflicts)
	}
}
