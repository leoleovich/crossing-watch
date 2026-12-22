package native

import "testing"

func TestNearExitBoardDepartureFusion(t *testing.T) {
	const id = "E000|fixture"
	for _, tc := range []struct{ station, direction, crossing string }{
		{"LDWNE", "N", "lansdowne"}, {"SMONT", "S", "sandymount"}, {"SIDNY", "N", "sydney"},
	} {
		t.Run(tc.station+tc.direction, func(t *testing.T) {
			if cx, ok := nearExitCrossing(tc.station, tc.direction); !ok || cx != tc.crossing {
				t.Fatalf("near platform exit: %s, %v", cx, ok)
			}
			d := &Day{State: NewState(), nearExitPrior: map[string]nearExitEstimate{id: {station: tc.station, issue: 1000, arrival: 980, departure: 1050}}}
			d.State.Meta[id] = TrainMeta{Direction: tc.direction}
			k := Key{Code: tc.station, Event: "D"}
			if got := d.inferredBoardEventTime(id, k, 1045, 1045); got != 1031.5 {
				t.Fatalf("fusion got %v want 1031.5", got)
			}
			d.nearExitPrior = nil
			if got := d.inferredBoardEventTime(id, k, 1045, 1045); got != 1031.5 {
				t.Fatalf("rebuild must retain the original inferred time: %v", got)
			}
			if got := d.inferredBoardEventTime(id, k, 1100, 1100); got != 1068 {
				t.Fatalf("no prior: %v", got)
			}
			if len(d.State.Stamps) != 0 {
				t.Fatal("synthetic timing was written as actual movement")
			}
		})
	}
}
func TestNearExitBoardDepartureGuards(t *testing.T) {
	const id = "E000|fixture"
	for _, tc := range []struct {
		name, station, dir, phase string
		issue, source             float64
		p                         nearExitEstimate
	}{
		{"arrival", "SMONT", "S", "A", 1045, 1045, nearExitEstimate{"SMONT", 1000, 980, 1050}},
		{"crossing_before_station", "SMONT", "N", "D", 1045, 1045, nearExitEstimate{"SMONT", 1000, 980, 1050}},
		{"different_station", "SMONT", "S", "D", 1045, 1045, nearExitEstimate{"LDWNE", 1000, 980, 1050}},
		{"old_prior", "SMONT", "S", "D", 1145, 1145, nearExitEstimate{"SMONT", 1000, 980, 1050}},
		{"future_prior", "SMONT", "S", "D", 995, 995, nearExitEstimate{"SMONT", 1000, 980, 1050}},
		{"future_source", "SMONT", "S", "D", 1045, 1049, nearExitEstimate{"SMONT", 1000, 980, 1050}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := &Day{State: NewState(), nearExitPrior: map[string]nearExitEstimate{id: tc.p}}
			d.State.Meta[id] = TrainMeta{Direction: tc.dir}
			if got := d.inferredBoardEventTime(id, Key{Code: tc.station, Event: tc.phase}, tc.issue, tc.source); got != tc.source-32 {
				t.Fatalf("invalid prior changed timestamp: %v", got)
			}
		})
	}
}

func TestNearExitBoardNeverAcceleratesDeparture(t *testing.T) {
	const id = "E000|fixture"
	d := &Day{State: NewState(), nearExitPrior: map[string]nearExitEstimate{id: {station: "SMONT", issue: 1000, arrival: 950, departure: 1000}}}
	d.State.Meta[id] = TrainMeta{Direction: "S"}
	if got := d.inferredBoardEventTime(id, Key{Code: "SMONT", Event: "D"}, 1045, 1045); got != 1013 {
		t.Fatalf("near platform estimate advanced: %v", got)
	}
}
