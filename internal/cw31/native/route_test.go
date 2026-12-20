package native

import (
	"crossingwatch/internal/cw31/trajectory"
	"fmt"
	"testing"
)

func TestAnalogNoPassageBeyondTheTrainsRoute(t *testing.T) {
	const x = float64(34000)
	through := []string{"CNLLY", "TARA", "PERSE", "GCDK", "LDWNE", "SMONT"}
	var trips []*Trip
	for i := 0; i < 6; i++ {
		s := x + float64(i)*35
		trips = append(trips, trajectory.NewTrip(fmt.Sprintf("E%03d|history", i), "S", "DART", through, map[Key]float64{
			{Code: "CNLLY", Event: "A"}: s, {Code: "CNLLY", Event: "D"}: s + 40, {Code: "TARA", Event: "A"}: s + 120, {Code: "TARA", Event: "D"}: s + 140,
			{Code: "PERSE", Event: "A"}: s + 220, {Code: "PERSE", Event: "D"}: s + 240, {Code: "GCDK", Event: "A"}: s + 330, {Code: "GCDK", Event: "D"}: s + 350,
			{Code: "LDWNE", Event: "A"}: s + 420, {Code: "LDWNE", Event: "D"}: s + 440, {Code: "SMONT", Event: "A"}: s + 520,
		}, nil))
	}
	f := trajectory.NewForecaster(trips)
	tg := []Key{{Code: "cx", Event: "lansdowne"}, {Code: "cx", Event: "serpentine"}}
	soft := x + 10
	if got := f.PredictTrain("E900|target", x+10, Anchor{Code: "CNLLY", Event: "A", Time: x}, []string{"CNLLY"}, "S", "DART", nil, tg, &soft, nil, nil); len(got) != 0 {
		t.Fatalf("terminating train got crossing forecasts %v", got)
	}
	if got := f.PredictTrain("E900|target", x+10, Anchor{Code: "CNLLY", Event: "A", Time: x}, through, "S", "DART", nil, tg, &soft, nil, nil); len(got) != 2 {
		t.Fatalf("through train got %v; want both crossings", got)
	}
}
