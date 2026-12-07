package main

import (
	"strings"
	"testing"
)

func TestCrossingMotionAfterObservedDeparture(t *testing.T) {
	const n int64 = 10000
	for _, tc := range []struct {
		name, direction, upstream, downstream string
		motionSeconds                         int64
	}{
		{"southbound", "S", "LDWNE", "SMONT", 50},
		{"northbound", "N", "SMONT", "LDWNE", 40},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q := NewTracker()
			departure := n - 5
			x := tr(q, "A", tc.direction, n, Stop{Code: tc.upstream, Order: 1, Departure: departure}, Stop{Code: tc.downstream, Order: 2, ExpectedA: n + 600})
			for _, v := range []int64{85, 90, 95} {
				addSample(q.Runs, tc.upstream+"/"+tc.downstream, v)
			}
			pred, _ := q.predictions(n)
			got := pred["serpentine"]
			if len(got) != 1 || got[0].ETA != departure+tc.motionSeconds || got[0].Basis != "Learned run after observed departure" {
				t.Fatal(got)
			}
			for _, stop := range q.LastPlans[x.ID] {
				if stop.Code == tc.downstream && stop.A != n+600 {
					t.Fatalf("learned crossing ETA rewrote the station forecast: %+v", stop)
				}
			}
			// An elapsed learned ETA is not an observed passage. Don't move it
			// forward or show clear while we still lack downstream confirmation.
			pred, _ = q.predictions(n + 70)
			if len(pred["serpentine"]) != 0 || len(q.CrossingConflicts["serpentine"]) != 1 {
				t.Fatal(pred["serpentine"], q.CrossingConflicts)
			}
			q.ingestDetail(x, []Stop{{Code: tc.downstream, Order: 2, Arrival: n + 70}}, n+71)
			pred, _ = q.predictions(n + 71)
			got = pred["serpentine"]
			// The observed 75-second bracket wins over the learned 90 seconds.
			want := departure + 42
			if tc.direction == "N" {
				want = departure + 33
			}
			if len(got) != 1 || got[0].ETA != want || got[0].Basis != "Passage inferred from observed stops" || len(q.CrossingConflicts["serpentine"]) != 0 {
				t.Fatal(got, q.CrossingConflicts)
			}
		})
	}
}

func TestCrossingMotionConservesUncertainAndBlockedSegments(t *testing.T) {
	const n int64 = 10000
	for _, tc := range []struct {
		name      string
		runs      []int64
		lead      int64
		wantQueue bool
	}{
		{"no-learning", nil, 0, false},
		{"sparse", []int64{80, 90}, 0, false},
		{"inconsistent", []int64{80, 90, 200}, 0, false},
		{"downstream-still-occupied-at-learned-arrival", []int64{85, 90, 95}, n + 300, false},
		{"downstream-departure-overdue", []int64{85, 90, 95}, n - 10, false},
		{"station-plan-already-queued", []int64{85, 90, 95}, n + 900, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q := NewTracker()
			x := tr(q, "A", "S", n, Stop{Code: "LDWNE", Order: 1, Departure: n - 5}, Stop{Code: "SMONT", Order: 2, ExpectedA: n + 600})
			for _, v := range tc.runs {
				addSample(q.Runs, "LDWNE/SMONT", v)
			}
			// A sample from the opposite direction cannot unlock this segment.
			for _, v := range []int64{85, 90, 95} {
				addSample(q.Runs, "SMONT/LDWNE", v)
			}
			if tc.lead != 0 {
				tr(q, "B", "S", n, Stop{Code: "SMONT", Order: 2, Arrival: n - 20, ExpectedD: tc.lead})
			}
			pred, _ := q.predictions(n)
			got := pred["serpentine"]
			if len(got) != 1 || got[0].ETA < n+300 || strings.Contains(got[0].Basis, "Learned run") || (x.Ahead != "") != tc.wantQueue {
				t.Fatal(got, x.Ahead)
			}
		})
	}
}

func TestMissingPlannedTimesDoNotBecomeEpochDurations(t *testing.T) {
	const n int64 = 1800000000
	q := NewTracker()
	x := tr(q, "A", "S", n, Stop{Code: "LDWNE", Order: 1, Arrival: n - 20, ExpectedD: n + 40})
	x.updateState(n)
	if got := fs(q.plan(x, n), "LDWNE").D; got != n+40 {
		t.Fatalf("dwell used epoch as arrival: %d", got)
	}

	y := tr(q, "B", "S", n, Stop{Code: "LDWNE", Order: 1, Departure: n - 10}, Stop{Code: "SMONT", Order: 2, ExpectedA: n - 20})
	addSample(q.Runs, "LDWNE/SMONT", 60)
	y.updateState(n)
	if got := fs(q.plan(y, n), "SMONT").A; got != n+50 {
		t.Fatalf("runtime used epoch as departure instead of learned fallback: %d", got)
	}
}
