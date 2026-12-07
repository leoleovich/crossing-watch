package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
)

type replayBundle struct {
	Diagnostics DiagnosticSnapshot `json:"diagnostics"`
	Forecast    Snapshot           `json:"forecast"`
	Trains      []TrainDiagnostic  `json:"trains"`
}

// syntheticReplay contains invented service IDs/times and public station
// codes. No production capture or device data is needed to run the tests.
func syntheticReplay() replayBundle {
	const now int64 = 1735732800
	makeTrain := func(code, direction string, seen int64, route ...string) TrainDiagnostic {
		d := TrainDiagnostic{ID: code + "|01 Jan 2025", Code: code, Direction: direction,
			Kind: "DART", LastSeen: seen, LastBoard: seen, LastDetail: seen}
		for i, station := range route {
			a := now + 90 + int64(i)*120
			b := BoardObservation{Station: station, Seen: seen, ExpectedArrival: a, ExpectedDeparture: a + 25}
			d.Boards = append(d.Boards, b)
			d.Stops = append(d.Stops, Stop{Code: station, Order: i + 1, ExpectedA: a, ExpectedD: a + 25})
		}
		return d
	}
	return replayBundle{
		Forecast:    Snapshot{Fetched: now},
		Diagnostics: DiagnosticSnapshot{Current: FeedStatus{OK: true}},
		Trains: []TrainDiagnostic{
			makeTrain("DEMO-TERMINATING", "S", now, "CNLLY"),
			makeTrain("DEMO-UNRESOLVED", "S", now-boardFresh-1, "GCDK", "LDWNE", "SMONT", "SIDNY", "BTSTN"),
			makeTrain("DEMO-BEYOND", "S", now, "LDWNE", "SMONT"),
			makeTrain("DEMO-THROUGH-s", "S", now, "GCDK", "LDWNE", "SMONT", "SIDNY", "BTSTN"),
			makeTrain("DEMO-THROUGH-n", "N", now, "BTSTN", "SIDNY", "SMONT", "LDWNE", "GCDK"),
		},
	}
}

func loadReplay(t *testing.T) (replayBundle, *Tracker) {
	t.Helper()
	b := syntheticReplay()
	if path := os.Getenv("CROSSING_REPLAY"); path != "" {
		raw, e := os.ReadFile(path)
		if e != nil {
			t.Fatal(e)
		}
		if e = json.Unmarshal(raw, &b); e != nil {
			t.Fatal(e)
		}
	}
	q := NewTracker()
	q.Stats.CurrentFeed = b.Diagnostics.Current.OK
	for _, d := range b.Trains {
		code, date, _ := strings.Cut(d.ID, "|")
		x := q.get(code, date, b.Forecast.Fetched)
		x.Direction = d.Direction
		x.Kind = d.Kind
		x.Origin = d.Origin
		x.Destination = d.Destination
		x.LastSeen = d.LastSeen
		x.LastBoard = d.LastBoard
		x.LastCurrent = d.LastCurrent
		x.LastAttempt = d.Movement.LastAttempt
		x.LastDetail = d.LastDetail
		x.DetailEmpty = d.MovementEmpty
		x.DetailStatus = d.Movement
		x.Delay = d.DelaySeconds
		x.ReportedLat = d.ReportedLat
		x.ReportedLon = d.ReportedLon
		x.CurrentStatus = d.CurrentStatus
		for _, v := range d.Boards {
			x.Board[v.Station] = Row{Code: code, Date: date, Station: v.Station, Direction: d.Direction, Kind: d.Kind, Origin: d.Origin, Destination: d.Destination, A: v.ExpectedArrival, D: v.ExpectedDeparture, LastLocation: v.LastLocation, ServerTime: v.SourceTime, Status: v.Status}
			x.BoardSeen[v.Station] = v.Seen
		}
		if len(d.Stops) > 0 {
			q.ingestDetail(x, d.Stops, d.LastDetail)
			for _, s := range d.Stops {
				x.Stops[s.Code] = s
			}
		}
	}
	return b, q
}
func TestReplaySnapshot(t *testing.T) {
	b, q := loadReplay(t)
	now := b.Forecast.Fetched
	pred, st := q.predictions(now)
	fmt.Printf("Synthetic replay: %d trains, %d adjusted, movement %d/%d\n", st.Tracked, st.CongestionAdjusted, st.MovementFresh, st.MovementNeeded)
	for _, c := range crossings {
		w := disruptions(c, pred[c.ID], now)
		fmt.Printf("%s: fixture=%d replay=%d conflicts=%v\n", c.ID, len(b.Forecast.Windows[c.ID]), len(w), q.CrossingConflicts[c.ID])
		for _, p := range pred[c.ID] {
			if p.Code == "DEMO-BEYOND" || p.Code == "DEMO-UNRESOLVED" {
				fmt.Printf("  %s %s eta +%ds %s\n", c.ID, p.Code, p.ETA-now, p.Basis)
			}
		}
		for _, v := range w {
			if len(v.Trains) > 3 {
				t.Fatal("invalid group size", v)
			}
		}
	}
}

// Synthetic regressions check model consistency, not actual barrier state.
func TestReplayKnownAnomalies(t *testing.T) {
	b, q := loadReplay(t)
	n := b.Forecast.Fetched
	pred, _ := q.predictions(n)
	for c, ps := range pred {
		for _, p := range ps {
			if p.Code == "DEMO-UNRESOLVED" || (c == "lansdowne" && p.Code == "DEMO-BEYOND") {
				t.Fatalf("unsupported forecast: %s %+v", c, p)
			}
		}
	}
	for _, c := range crossings {
		found := false
		for _, id := range q.CrossingConflicts[c.ID] {
			if strings.HasPrefix(id, "DEMO-UNRESOLVED|") {
				found = true
			}
		}
		if !found {
			t.Fatalf("missing unresolved indication: %s", c.ID)
		}
	}
}

func TestUnresolvedHoldAcrossPollsThenRecovery(t *testing.T) {
	q := NewTracker()
	n := int64(1796647832)
	x := tr(q, "DEMO-UNRESOLVED", "S", n, Stop{Code: "GCDK", Order: 1, Arrival: n - 2810, ExpectedD: n - 2750}, Stop{Code: "LDWNE", Order: 2, ExpectedA: n - 2630, ExpectedD: n - 2600}, Stop{Code: "SMONT", Order: 3, ExpectedA: n - 2510, ExpectedD: n - 2480})
	// Simulated current-position updates without new movement evidence.
	for i := 0; i < 5; i++ {
		now := n + int64(i*45)
		x.LastCurrent = now
		x.LastSeen = now
		x.CurrentStatus = "R"
		x.LastDetail = now
		ps, _ := q.predictions(now)
		if len(ps["serpentine"]) != 0 || len(q.CrossingConflicts["serpentine"]) != 1 {
			t.Fatal(now, ps, q.CrossingConflicts)
		}
	}
	// Simulated confirmed departure and refreshed downstream expectation.
	now := n + 225
	x.LastSeen = now
	x.LastCurrent = now
	q.ingestDetail(x, []Stop{{Code: "GCDK", Order: 1, Arrival: n - 2810, Departure: now - 5}, {Code: "LDWNE", Order: 2, ExpectedA: now + 110, ExpectedD: now + 140}, {Code: "SMONT", Order: 3, ExpectedA: now + 230, ExpectedD: now + 260}}, now)
	ps, _ := q.predictions(now)
	if len(ps["serpentine"]) != 1 || ps["serpentine"][0].ETA <= now || len(q.CrossingConflicts["serpentine"]) != 0 {
		t.Fatal(ps, q.CrossingConflicts)
	}
}
