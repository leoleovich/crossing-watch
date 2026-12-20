package native

import (
	"crossingwatch/internal/cw31/trajectory"
	"fmt"
	"math"
	"testing"
)

func TestNearbyDepartureFloorDoesNotMoveTheNextCrossing(t *testing.T) {
	const epoch float64 = 36000
	for _, tt := range []struct {
		direction string
		route     []string
		departure string
		deltas    []float64
		crossing  string
	}{
		{"S", []string{"GCDK", "LDWNE", "SMONT", "SIDNY", "BTSTN"}, "SMONT", []float64{0, 90, 180, 640, 760}, "sandymount"},
	} {
		t.Run(tt.direction, func(t *testing.T) {
			var analogs []*Trip
			for i := 0; i < 8; i++ {
				a := epoch + float64(i*55)
				ev := map[Key]float64{}
				for j, s := range tt.route {
					ev[Key{Code: s, Event: "A"}] = a + tt.deltas[j] - 20
					ev[Key{Code: s, Event: "D"}] = a + tt.deltas[j]
				}
				analogs = append(analogs, trajectory.NewTrip(fmt.Sprintf("E%03d|synthetic", i), tt.direction, "DART", tt.route, ev, nil))
			}
			f := trajectory.NewForecaster(analogs)
			anchor := Anchor{Code: tt.route[0], Event: "D", Time: epoch}
			schedule := map[string][2]float64{tt.departure: {epoch + 100, epoch + 300}}
			ref := f.PredictTrain("E999|target", epoch, anchor, tt.route, tt.direction, "DART", schedule, defaultTargets, nil, nil, nil)
			run := func() map[Key]Estimate {
				return withNearbyDeparture(f)("E999|target", epoch, anchor, tt.route, tt.direction, "DART", schedule, defaultTargets, nil, nil, nil)
			}
			got := run()
			target := Key{Code: "cx", Event: tt.crossing}
			next := Key{Code: "cx", Event: "sydney"}
			if got[target][0] <= ref[target][0] || got[target][0] < epoch+300-f.P["floor"] {
				t.Fatalf("crossing ignored nearby departure floor: without %v with %v", ref[target], got[target])
			}
			if got[next] != ref[next] {
				t.Fatalf("shifted the next crossing: before %v after %v", ref[next], got[next])
			}
			if _, ok := got[Key{Code: tt.departure, Event: "D"}]; ok {
				t.Fatal("leaked internal departure estimate")
			}
			schedule[tt.departure] = [2]float64{epoch + 100, epoch + 900}
			limited := run()
			if limited[next] != ref[next] || math.Abs(limited[target][0]+gateTravel(tt.crossing, "sydney")-ref[next][0]) > 1e-6 {
				t.Fatalf("did not preserve next crossing and legal run time: %v", limited)
			}
			observed := Anchor{Code: tt.departure, Event: "D", Time: epoch + 120}
			seen := withNearbyDeparture(f)("E999|target", epoch+160, observed, tt.route, tt.direction, "DART", schedule, defaultTargets, nil, nil, nil)
			seenRef := f.PredictTrain("E999|target", epoch+160, observed, tt.route, tt.direction, "DART", schedule, defaultTargets, nil, nil, nil)
			if seen[target][0] == 0 || seen[target] != seenRef[target] {
				t.Fatalf("schedule pushed back a recorded early departure: %v vs %v", seen[target], seenRef[target])
			}

		})
	}
}
