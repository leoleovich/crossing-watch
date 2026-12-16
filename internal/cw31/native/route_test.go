package native

import (
	"fmt"
	"testing"
)

func TestAnalogNoPassageBeyondTheTrainsRoute(t *testing.T) {
	const x = float64(34000)
	through := []string{"CNLLY", "TARA", "PERSE", "GCDK", "LDWNE", "SMONT"}
	var trips []*Trip
	for i := 0; i < 6; i++ {
		s := x + float64(i)*35
		trips = append(trips, NewTrip(fmt.Sprintf("E%03d|history", i), "S", "DART", through, map[Key]float64{
			{"CNLLY", "A"}: s, {"CNLLY", "D"}: s + 40, {"TARA", "A"}: s + 120, {"TARA", "D"}: s + 140,
			{"PERSE", "A"}: s + 220, {"PERSE", "D"}: s + 240, {"GCDK", "A"}: s + 330, {"GCDK", "D"}: s + 350,
			{"LDWNE", "A"}: s + 420, {"LDWNE", "D"}: s + 440, {"SMONT", "A"}: s + 520,
		}, nil))
	}
	f := NewForecaster(trips)
	tg := []Key{{"cx", "lansdowne"}, {"cx", "serpentine"}}
	soft := x + 10
	if got := f.PredictTrain("E900|target", x+10, Anchor{"CNLLY", "A", x}, []string{"CNLLY"}, "S", "DART", nil, tg, &soft, nil, nil); len(got) != 0 {
		t.Fatalf("terminating train got crossing forecasts %v", got)
	}
	if got := f.PredictTrain("E900|target", x+10, Anchor{"CNLLY", "A", x}, through, "S", "DART", nil, tg, &soft, nil, nil); len(got) != 2 {
		t.Fatalf("through train got %v; want both crossings", got)
	}
}
