package main

import (
	"encoding/json"
	"os"
	"reflect"
	"sort"
	"testing"
)

func hasID(ids []string, id string) bool {
	for _, v := range ids {
		if v == id {
			return true
		}
	}
	return false
}

func TestSyntheticReplayOneStaleTrain(t *testing.T) {
	b, q := loadReplay(t)
	n := b.Forecast.Fetched
	pred, before := q.predictions(n)
	var id string
	for k, x := range q.Trains {
		if x.Code == "DEMO-TERMINATING" {
			id = k
			x.LastSeen = n - boardFresh - 1
			break
		}
	}
	if id == "" {
		t.Fatal("fixture missing terminating train")
	}
	after, stats := q.predictions(n)
	if stats.Stale != before.Stale+1 || feedMode(len(stations), stats) != "degraded" {
		t.Fatal(stats)
	}
	for _, c := range crossings {
		a, b := disruptions(c, pred[c.ID], n), disruptions(c, after[c.ID], n)
		if !reflect.DeepEqual(a, b) || hasID(q.CrossingConflicts[c.ID], id) {
			t.Fatalf("irrelevant stale train changed %s", c.ID)
		}
	}
	t.Logf("Synthetic replay: one stale terminating train; all five crossing forecasts unchanged; mode=%s", feedMode(len(stations), stats))
	// Optional export for local browser integration testing, not runtime storage.
	if path := os.Getenv("CROSSING_BROWSER_FIXTURE"); path != "" {
		good := []string{}
		for k := range stations {
			good = append(good, k)
		}
		sort.Strings(good)
		s := Snapshot{Fetched: n, Mode: feedMode(len(stations), stats), Boards: good, Crossings: crossings, Windows: map[string][]Window{}, Stats: stats, Version: version, CrossingConflicts: q.CrossingConflicts}
		for _, c := range crossings {
			s.Windows[c.ID] = disruptions(c, after[c.ID], n)
		}
		s.Reasons = qualityReasons(s)
		data, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestStaleApproachingTrainLocalAndRecovery(t *testing.T) {
	q := NewTracker()
	n := int64(10000)
	x := tr(q, "approach", "S", n-151, Stop{Code: "LDWNE", Order: 1, Arrival: n - 200, Departure: n - 180}, Stop{Code: "SMONT", Order: 2, ExpectedA: n + 120, ExpectedD: n + 150})
	p, st := q.predictions(n)
	if st.Stale != 1 || len(p["serpentine"]) != 0 || !hasID(q.CrossingConflicts["serpentine"], x.ID) {
		t.Fatal(st, p, q.CrossingConflicts)
	}
	for _, id := range []string{"lansdowne", "sandymount", "sydney", "merrion"} {
		if hasID(q.CrossingConflicts[id], x.ID) {
			t.Fatal("unrelated crossing", id)
		}
	}
	x.LastSeen = n + 45
	q.ingestDetail(x, []Stop{{Code: "LDWNE", Order: 1, Arrival: n - 200, Departure: n - 180}, {Code: "SMONT", Order: 2, Arrival: n + 35, Departure: n + 40}}, n+45)
	_, st = q.predictions(n + 45)
	if st.Stale != 0 || hasID(q.CrossingConflicts["serpentine"], x.ID) {
		t.Fatal(st, q.CrossingConflicts)
	}
}

func TestStaleConfirmedBeyondCrossing(t *testing.T) {
	q := NewTracker()
	n := int64(10000)
	x := tr(q, "past", "S", n-160, Stop{Code: "LDWNE", Order: 1, Departure: n - 300}, Stop{Code: "SMONT", Order: 2, Arrival: n - 180, Departure: n - 170})
	_, _ = q.predictions(n)
	if hasID(q.CrossingConflicts["serpentine"], x.ID) {
		t.Fatal(q.CrossingConflicts)
	}
}
