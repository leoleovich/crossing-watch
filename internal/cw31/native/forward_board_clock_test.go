package native

import "testing"

func TestForwardBoardTrialRequiresIndependentCurrentMarker(t *testing.T) {
	const id = "E000|fixture"
	const n = 1100.0
	a := Anchor{Code: "GCDK", Event: "A", Time: 950}
	makeDay := func() *Day {
		d := &Day{State: NewState(), Routes: map[string]Route{id: {Seq: []string{"GCDK", "LDWNE", "SMONT"}}}, names: map[string]string{"Dock": "GCDK", "Road": "LDWNE", "Mount": "SMONT"}}
		d.State.Meta[id] = TrainMeta{Code: "E000", Direction: "S", Kind: "DART"}
		d.State.Boards = []BoardIssue{
			{At: 1050, Rows: map[string]boardEvidence{id: {Latest: 1040, LatestLocation: BoardObservation{1040, "Arrived Dock"}}}},
			{At: n, Rows: map[string]boardEvidence{id: {Latest: 1095, LatestLocation: BoardObservation{1095, "Departed Road"}}}},
		}
		d.same = &sameDay{bound: map[string][]evidenceBound{id: {{n, Key{Code: "LDWNE", Event: "D"}, 1082}}}}
		x := boardAt(1095, "Departed Road")
		x.Seen = 1100
		x.Station = "SMONT"
		x.ExpectedArrival = 1130
		y := x
		y.Station = "LDWNE"
		y.ExpectedArrival = 0
		d.issueBoards = map[string][]Board{id: {x, y}}
		return d
	}
	d := makeDay()
	trial, key, want, ok := d.forwardObservationClock(n, id, a)
	if !ok || trial.anchor != a || trial.clock != 1040 || key != (Key{Code: "SMONT", Event: "A"}) || want != 1130 {
		t.Fatalf("valid marker missing: %+v %+v %v %v", trial, key, want, ok)
	}
	for _, test := range []struct {
		name   string
		mutate func(*Day)
	}{
		{"no bound", func(d *Day) { delete(d.same.bound, id) }},
		{"old bound", func(d *Day) { d.same.bound[id][0].at = n - 121 }},
		{"single board", func(d *Day) { d.issueBoards[id] = d.issueBoards[id][:1] }},
		{"duplicate station", func(d *Day) { d.issueBoards[id][1].Station = "SMONT" }},
		{"contradictory board", func(d *Day) { d.issueBoards[id][1].LastLocation = "Arrived Dock" }},
		{"wrong prior position", func(d *Day) {
			q := d.State.Boards[0].Rows[id]
			q.LatestLocation.LastLocation = "Departed Dock"
			d.State.Boards[0].Rows[id] = q
		}},
		{"stale prior", func(d *Day) {
			q := d.State.Boards[0].Rows[id]
			q.LatestLocation.SourceTime = 970
			d.State.Boards[0].Rows[id] = q
		}},
		{"future bound", func(d *Day) { d.same.bound[id][0].at = n + 1 }},
		{"missing adjacent prediction", func(d *Day) { d.issueBoards[id][0].ExpectedArrival = 0 }},
	} {
		t.Run(test.name, func(t *testing.T) {
			d := makeDay()
			test.mutate(d)
			if _, _, _, ok := d.forwardObservationClock(n, id, a); ok {
				t.Fatal("invalid source correction accepted")
			}
		})
	}
}
