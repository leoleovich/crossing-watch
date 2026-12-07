package main

import "testing"

func TestNoResurrectionFromLaterReportedArrival(t *testing.T) {
	q := NewTracker()
	n := int64(1796647475)
	// Reproduce the structural E224 failure: future station board values
	// coexist with a reported arrival well beyond the selected crossing.
	x := tr(q, "E224", "S", n, Stop{Code: "DLERY", Order: 8, Arrival: n - 185, ExpectedD: n + 30})
	x.Board["LDWNE"] = Row{A: n + 90, D: n + 150}
	x.BoardSeen["LDWNE"] = n
	x.Board["SMONT"] = Row{A: n + 240, D: n + 270}
	x.BoardSeen["SMONT"] = n
	pred, _ := q.predictions(n)
	if len(pred["serpentine"]) != 0 {
		t.Fatal(pred["serpentine"])
	}
	x.LastCurrent = n
	x.CurrentStatus = "R"
	x.ReportedLat = 53.347
	x.ReportedLon = -6.25425
	pred, _ = q.predictions(n)
	if len(pred["serpentine"]) != 1 || pred["serpentine"][0].Basis != "Conflicting movement records · provisional station estimate" || len(q.CrossingConflicts["serpentine"]) != 1 {
		t.Fatal(pred, q.CrossingConflicts)
	}
}
func TestHealthyBaselineNotInflatedByLearnedMedians(t *testing.T) {
	q := NewTracker()
	n := int64(10000)
	x := tr(q, "A", "S", n, Stop{Code: "LDWNE", Order: 1, ExpectedA: n + 60, ExpectedD: n + 90}, Stop{Code: "SMONT", Order: 2, ExpectedA: n + 180, ExpectedD: n + 210})
	addSample(q.Runs, "LDWNE/SMONT", 400)
	addSample(q.Dwells, "S/LDWNE", 240)
	x.updateState(n)
	p := q.plan(x, n)
	if p.Adjusted || fs(p, "SMONT").A != n+180 || fs(p, "LDWNE").D != n+90 {
		t.Fatal(p)
	}
}
func TestExpiredPredictionDoesNotBecomeNow(t *testing.T) {
	q := NewTracker()
	n := int64(10000)
	tr(q, "A", "S", n, Stop{Code: "LDWNE", Order: 1, ExpectedA: n - 240, ExpectedD: n - 210}, Stop{Code: "SMONT", Order: 2, ExpectedA: n - 120, ExpectedD: n - 90})
	p, _ := q.predictions(n)
	if len(p["serpentine"]) != 0 {
		t.Fatal(p)
	}
}
func TestRecentReportedPassRetainedOnlyAtActualTime(t *testing.T) {
	q := NewTracker()
	n := int64(10000)
	tr(q, "A", "S", n, Stop{Code: "LDWNE", Order: 1, Arrival: n - 100, Departure: n - 80}, Stop{Code: "SMONT", Order: 2, Arrival: n - 20})
	p, _ := q.predictions(n)
	if len(p["serpentine"]) != 1 || p["serpentine"][0].ETA >= n {
		t.Fatal(p)
	}
}
