package native

import (
	"crossingwatch/internal/cw31/trajectory"
	"fmt"
	"math"
	"testing"
)

func TestOriginScheduleContinuesPastEntryAbstentionBoundary(t *testing.T) {
	const id = "E900|fixture"
	const depart = int64(34000)
	const before = depart - 905
	const issue = depart - 860
	seq := []string{"CNLLY", "TARA", "PERSE", "GCDK", "LDWNE", "SMONT"}
	offset := []int64{0, 100, 200, 320, 420, 520}
	r := make([]Stop, len(seq))
	var analogs []*Trip
	for j, c := range seq {
		r[j] = Stop{Code: c, Order: j + 1, ScheduledA: depart + offset[j], ScheduledD: depart + offset[j]}
	}
	for i := 0; i < 6; i++ {
		events := make(map[Key]float64)
		for j, c := range seq {
			v := float64(depart+offset[j]) + float64(i*15)
			events[Key{Code: c, Event: "A"}], events[Key{Code: c, Event: "D"}] = v, v
		}
		analogs = append(analogs, trajectory.NewTrip(fmt.Sprintf("E%03d|history", i), "S", "DART", seq, events, nil))
	}
	row := func(at int64) Train {
		return Train{ID: id, Code: "E900", Direction: "S", State: "scheduled", Boards: []Board{
			{Station: "CNLLY", SourceTime: boardAt(at, "").SourceTime, Seen: at, ExpectedDeparture: depart},
			{Station: "LDWNE", SourceTime: boardAt(at, "").SourceTime, Seen: at, ExpectedArrival: depart + 420},
		}}
	}
	for _, tc := range []struct {
		name      string
		mutate    func(*Day, *Train)
		at        int64
		wantCarry bool
	}{
		{"continued", nil, issue, true},
		{"cancelled", func(d *Day, x *Train) { d.cancelledOrigin = map[string]int64{id: issue} }, issue, false},
		{"no previous forecast", func(d *Day, x *Train) { d.previousOrigin = nil }, issue, false},
		{"stale evidence", func(d *Day, x *Train) { x.Boards[0].Seen = issue - 91 }, issue, false},
		{"old upstream clock", func(d *Day, x *Train) { x.Boards[0].SourceTime = boardAt(issue-91, "").SourceTime }, issue, false},
		{"one board only", func(d *Day, x *Train) { x.Boards = x.Boards[:1] }, issue, false},
		{"timing disagreement", func(d *Day, x *Train) { x.Boards[1].ExpectedArrival += 180 }, issue, false},
		{"route changed", func(d *Day, x *Train) {
			d.previousOrigin[id] = originForecast{float64(before), float64(depart), "CNLLY|TARA"}
		}, issue, false},
		{"origin overdue", func(d *Day, x *Train) {
			d.previousOrigin[id] = originForecast{float64(depart - 45), float64(depart), "CNLLY|TARA|PERSE|GCDK|LDWNE|SMONT"}
		}, depart + 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := entryDay(t, float64(before), []Train{row(before)}, map[string][]Stop{id: r})
			d.forecaster = trajectory.NewForecaster(analogs)
			marker := Key{Code: "cx", Event: "lansdowne"}
			old := d.TrainForecast(float64(before), id, nil)
			if old[marker][0] <= float64(depart) {
				t.Fatalf("fixture has no initial schedule-based forecast: %v", old)
			}
			d.rememberOriginWindows(float64(before), Result{Epoch: before, Windows: map[string][]Window{"lansdowne": {
				{Start: int64(old[marker][0]) - 145, End: int64(old[marker][0]) + 25, Members: []Member{{ID: id, ETA: int64(old[marker][0])}}},
			}}})
			next := row(tc.at)
			if tc.mutate != nil {
				tc.mutate(d, &next)
			}
			if err := d.Ingest(float64(tc.at), []Train{next}, nil, 0); err != nil {
				t.Fatal(err)
			}
			got := d.TrainForecast(float64(tc.at), id, nil)
			if q, exists := got[marker]; exists != tc.wantCarry || exists && q != old[marker] {
				t.Fatalf("unexpected continuation; prev=%v next=%v", old, got)
			}
			if _, observed := d.anchor(id, float64(tc.at)); observed {
				t.Fatal("timetable support became a movement observation")
			}
		})
	}
}

// A service the boards list at its corridor origin before it runs, timed there more than ten
// minutes from the timetable its code has in the history (as on a weekend timetable), starts from
// the board's expected departure. Following the history timetable would roll a closure that is not
// coming forward with the clock until the service appears (CW-07).
func TestOriginBoardOverridesAForeignTimetable(t *testing.T) {
	const id = "E900|fixture"
	const timetable = int64(34000) // the code's departure in the history timetable
	seq := []string{"CNLLY", "TARA", "PERSE", "GCDK", "LDWNE", "SMONT"}
	offset := []int64{0, 100, 200, 320, 420, 520}
	route := Route{Seq: seq, Schedule: map[string][2]float64{}}
	var analogs []*Trip
	for j, c := range seq {
		v := float64(timetable + offset[j])
		route.Schedule[c] = [2]float64{v, v}
	}
	route.Schedule["CNLLY"] = [2]float64{0, float64(timetable)} // an origin has no arrival
	for i := 0; i < 6; i++ {
		events := make(map[Key]float64)
		for j, c := range seq {
			v := float64(timetable+offset[j]) + float64(i*15)
			events[Key{Code: c, Event: "A"}], events[Key{Code: c, Event: "D"}] = v, v
		}
		analogs = append(analogs, trajectory.NewTrip(fmt.Sprintf("E%03d|history", i), "S", "DART", seq, events, nil))
	}
	marker := Key{Code: "cx", Event: "lansdowne"}
	forecast := func(issue int64, boards []Board) (Estimate, bool) {
		t.Helper()
		train := Train{ID: id, Code: "E900", Direction: "S", Kind: "DART", State: "scheduled", Boards: boards}
		d := &Day{State: NewState(), Routes: map[string]Route{"E900": route}, names: map[string]string{}}
		if err := d.Ingest(float64(issue), []Train{train}, nil, 0); err != nil {
			t.Fatal(err)
		}
		d.RebuildSameDay()
		d.forecaster = trajectory.NewForecaster(analogs)
		q, ok := d.TrainForecast(float64(issue), id, nil)[marker]
		return q, ok
	}
	origin := func(issue, departure int64) Board {
		return Board{Station: "CNLLY", SourceTime: boardAt(issue, "").SourceTime, Seen: issue, ExpectedDeparture: departure}
	}
	issue := timetable + 600 // the history timetable departure is ten minutes overdue
	base, ok := forecast(issue, nil)
	if !ok {
		t.Fatal("fixture: no timetable forecast")
	}
	run := base[0] - float64(issue) // the timetable forecast starts at the issue: the overdue departure rolls on
	board := timetable + 3000       // the board expects the service fifty minutes after the timetable
	if q, ok := forecast(issue, []Board{origin(issue, board)}); !ok || math.Abs(q[0]-(float64(board)+run)) > 1 {
		t.Fatalf("board departure %v: want the forecast from it (%v), got %v (timetable forecast %v)", board, float64(board)+run, q, base)
	}
	for name, rows := range map[string][]Board{
		"board within ten minutes of the timetable": {origin(issue, timetable+300)},
		"board row no longer current":               {func() Board { b := origin(issue, board); b.Seen = issue - 91; return b }()},
		"board at another station":                  {{Station: "LDWNE", SourceTime: boardAt(issue, "").SourceTime, Seen: issue, ExpectedDeparture: board}},
		"board already reports a movement":          {func() Board { b := origin(issue, board); b.LastLocation = "Arrived Dublin Connolly"; return b }()},
	} {
		if q, ok := forecast(issue, rows); !ok || q != base {
			t.Fatalf("%s: the timetable forecast must stand: got %v want %v", name, q, base)
		}
	}
}
