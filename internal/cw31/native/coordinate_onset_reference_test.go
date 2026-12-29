package native

import (
	"math"
	"testing"
)

func TestCoordinateOnsetReferenceKeepsSmallPositiveReleaseRevisionSeparate(t *testing.T) {
	const cx = "sandymount"
	const id = "E123|fixture"
	k := Key{Code: "cx", Event: cx}
	mk := func(v float64) GateInput {
		return GateInput{Issue: 900, Directions: map[string]string{id: "S"}, Forecasts: map[string]map[Key]Estimate{id: {k: {v, v - 20, v + 20, 10}}}}
	}
	stock := mk(1050)
	old, _ := GateForecast(stock)
	trial := mk(1055)
	trial.closingReference = stock.Forecasts
	got, _ := GateForecast(trial)
	if len(old[cx]) != 1 || len(got[cx]) != 1 || got[cx][0].Unsupported || math.Abs(got[cx][0].Start-old[cx][0].Start) > gateSettleEps || math.Abs(got[cx][0].End-old[cx][0].End-5) > gateSettleEps {
		t.Fatalf("stock %+v trial %+v", old[cx], got[cx])
	}
	trial = mk(1061)
	trial.closingReference = stock.Forecasts
	got, _ = GateForecast(trial)
	if math.Abs(got[cx][0].Start-old[cx][0].Start-11) > gateSettleEps {
		t.Fatal("large trajectory update incorrectly held onset")
	}
}
