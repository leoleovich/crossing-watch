package native

import (
	"crossingwatch/internal/cw31/trajectory"
	"fmt"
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
