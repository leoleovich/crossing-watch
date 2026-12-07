package main

import (
	"fmt"
	"testing"
	"time"
)

func tr(t *Tracker, code, dir string, now int64, ss ...Stop) *TrackedTrain {
	x := t.get(code, "07 Dec 2026", now)
	x.LastSeen = now
	x.Direction = dir
	t.ingestDetail(x, ss, now)
	return x
}
func fs(p *Plan, k string) ForecastStop {
	for _, s := range p.Stops {
		if s.Code == k {
			return s
		}
	}
	return ForecastStop{}
}
func TestHeldTrainReconcilesAndReleases(t *testing.T) {
	q := NewTracker()
	n := int64(10000)
	x := tr(q, "A", "S", n, Stop{Code: "LDWNE", Order: 1, Arrival: n - 180, ExpectedA: n - 180, ExpectedD: n - 120}, Stop{Code: "SMONT", Order: 2, ExpectedA: n - 30, ExpectedD: n + 10})
	x.updateState(n)
	if x.State != "departure overdue" || x.Dwell != 180 {
		t.Fatal(x.State, x.Dwell)
	}
	p := q.plan(x, n)
	if !p.Unresolved || fs(p, "LDWNE").D != n-120 || fs(p, "SMONT").A != n-30 {
		t.Fatal(p.Stops)
	}
	pred, _ := q.predictions(n)
	if len(pred["serpentine"]) != 0 || !hasID(q.CrossingConflicts["serpentine"], x.ID) {
		t.Fatal(pred, q.CrossingConflicts)
	}
	q.ingestDetail(x, []Stop{{Code: "LDWNE", Order: 1, Arrival: n - 180, Departure: n + 20, ExpectedA: n - 180, ExpectedD: n - 120}, {Code: "SMONT", Order: 2, ExpectedA: n + 110, ExpectedD: n + 140}}, n+21)
	x.updateState(n + 21)
	if x.State != "departed" || fs(q.plan(x, n+21), "LDWNE").D != n+20 {
		t.Fatal(x.State)
	}
}
func TestQueueBehindHeldLeader(t *testing.T) {
	q := NewTracker()
	n := int64(10000)
	a := tr(q, "A", "S", n, Stop{Code: "PERSE", Order: 1, Arrival: n - 300, ExpectedD: n + 180, ExpectedA: n - 300}, Stop{Code: "GCDK", Order: 2, ExpectedA: n + 240, ExpectedD: n + 270}, Stop{Code: "LDWNE", Order: 3, ExpectedA: n + 350, ExpectedD: n + 380})
	b := tr(q, "B", "S", n, Stop{Code: "TARA", Order: 1, Arrival: n - 30, ExpectedA: n - 30, ExpectedD: n + 10}, Stop{Code: "PERSE", Order: 2, ExpectedA: n + 70, ExpectedD: n + 100}, Stop{Code: "GCDK", Order: 3, ExpectedA: n + 160, ExpectedD: n + 190}, Stop{Code: "LDWNE", Order: 4, ExpectedA: n + 270, ExpectedD: n + 300})
	a.updateState(n)
	b.updateState(n)
	pa, pb := q.plan(a, n), q.plan(b, n)
	q.constrain([]*Plan{pb, pa})
	if !pb.Adjusted || b.Ahead != a.ID || fs(pb, "PERSE").A < fs(pa, "PERSE").D || fs(pb, "LDWNE").A < fs(pa, "LDWNE").D {
		t.Fatal(pb.Stops, b.Ahead)
	}
}
func TestMovementXMLAndScope(t *testing.T) {
	q := NewTracker()
	n := time.Date(2026, 12, 7, 9, 10, 0, 0, dublin).Unix()
	x := q.get("E123", "2026-12-07", n)
	data := `<ArrayOfObjTrainMovements xmlns="http://api.irishrail.ie/realtime/"><objTrainMovements><TrainCode>E123</TrainCode><TrainDate>07 Dec 2026</TrainDate><LocationCode>CNLLY</LocationCode><LocationOrder>4</LocationOrder><ExpectedArrival>09:02</ExpectedArrival><ExpectedDeparture>09:03</ExpectedDeparture><Arrival>09:05:12</Arrival><Departure>00:00</Departure></objTrainMovements><objTrainMovements><TrainCode>E123</TrainCode><TrainDate>07 Dec 2026</TrainDate><LocationCode>OUTSIDE</LocationCode><LocationOrder>5</LocationOrder></objTrainMovements></ArrayOfObjTrainMovements>`
	s, e := parseMovements([]byte(data), x, n)
	if e != nil || len(s) != 1 || s[0].Arrival != n-288 || s[0].Departure != 0 {
		t.Fatal(s, e)
	}
}
func TestBoundedMemoryEvictionAndStale(t *testing.T) {
	q := NewTracker()
	n := int64(10000)
	x := tr(q, "A", "S", n, Stop{Code: "LDWNE", Order: 1, Arrival: n - 20, ExpectedD: n + 30})
	x.updateState(n + 151)
	if x.State != "stale" {
		t.Fatal(x.State)
	}
	q.evict(n + 601)
	if len(q.Trains) != 0 || q.Stats.Evicted != 1 {
		t.Fatal(q)
	}
	for i := 0; i < maxTracked+20; i++ {
		q.get(fmt.Sprint(i), "07 Dec 2026", n)
	}
	if len(q.Trains) != maxTracked {
		t.Fatal(len(q.Trains))
	}
}
func TestActualSurvivesMissingFieldAndNoDoubleLearning(t *testing.T) {
	q := NewTracker()
	n := int64(10000)
	x := tr(q, "A", "S", n, Stop{Code: "PERSE", Order: 1, Arrival: n - 200, Departure: n - 170}, Stop{Code: "GCDK", Order: 2, Arrival: n - 80, Departure: n - 40})
	q.ingestDetail(x, []Stop{{Code: "PERSE", Order: 1}, {Code: "GCDK", Order: 2}}, n+30)
	if x.Stops["PERSE"].Departure != n-170 || len(q.Runs["PERSE/GCDK"].Values) != 1 {
		t.Fatal(x.Stops, q.Runs)
	}
}
func TestAutomaticValidation(t *testing.T) {
	q := NewTracker()
	n := int64(10000)
	x := tr(q, "A", "S", n, Stop{Code: "LDWNE", Order: 1, Arrival: n - 120, ExpectedA: n - 120, ExpectedD: n - 60, ScheduledD: n - 300}, Stop{Code: "SMONT", Order: 2, ExpectedA: n + 95, ExpectedD: n + 125, ScheduledA: n - 210})
	q.predictions(n)
	q.ingestDetail(x, []Stop{{Code: "LDWNE", Order: 1, Arrival: n - 120, Departure: n + 10}, {Code: "SMONT", Order: 2, Arrival: n + 100, Departure: n + 130}}, n+140)
	_, st := q.predictions(n + 140)
	if st.Validated != 2 || st.MeanAbsError != 5 || st.BaselineMAE != 37.5 || st.HorizonErrors[0].Count != 2 {
		t.Fatal(st)
	}
}
func TestNoUpcomingCrossingAfterConfirmedPass(t *testing.T) {
	q := NewTracker()
	n := int64(10000)
	tr(q, "A", "S", n, Stop{Code: "LDWNE", Order: 1, Arrival: n - 600, Departure: n - 550}, Stop{Code: "SMONT", Order: 2, Arrival: n - 400, Departure: n - 350}, Stop{Code: "SIDNY", Order: 3, ExpectedA: n + 60, ExpectedD: n + 90})
	p, _ := q.predictions(n)
	if len(p["serpentine"]) != 0 {
		t.Fatal(p)
	}
}
func TestFairPolling(t *testing.T) {
	q := NewTracker()
	n := int64(10000)
	a := tr(q, "A", "S", n, Stop{Code: "LDWNE", Order: 1, Arrival: n - 20})
	b := tr(q, "B", "S", n, Stop{Code: "SMONT", Order: 1, Arrival: n - 20})
	a.LastAttempt = n
	b.LastAttempt = n - 100
	if got := q.candidates(n, 1); len(got) != 1 || got[0] != b {
		t.Fatal(got)
	}
}
