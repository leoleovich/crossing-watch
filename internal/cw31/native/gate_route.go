package native

import (
	"math"
	"slices"
)

func validGateDirection(d string) bool { return d == "N" || d == "S" }

var gateNorthOrder = func() []string {
	order := slices.Clone(CrossingOrder)
	slices.Reverse(order)
	return order
}()

func gateRoute(direction string) []string {
	switch direction {
	case "N":
		return gateNorthOrder
	case "S":
		return CrossingOrder
	}
	return nil
}

// GateInput is the as-of input to the gate solver. All clocks are in
// the same seconds scale and stamps contain only events known at Issue.
type GateInput struct {
	Issue          float64
	Directions     map[string]string
	Forecasts      map[string]map[Key]Estimate
	Stamps         map[string]map[Key]float64
	PredictEvent   func(tid string, key Key) (float64, bool)
	CarryCrossings map[string]map[string]bool // optional restriction for carried train IDs
	Over           map[string]map[string]float64
	Theta          float64
	joinRetry      map[string]gateJoinPair
}

func VisiblePassage(direction, crossing string, stamps map[Key]float64) (float64, bool) {
	crossKM, ok := CX[crossing]
	if !ok || !validGateDirection(direction) {
		return 0, false
	}
	var codes []string
	for k := range stamps {
		codes = append(codes, k.Code)
	}
	a, b, ok := bracket(direction, crossKM, codes)
	if !ok {
		return 0, false
	}
	da, ab := stamps[Key{a, "D"}], stamps[Key{b, "A"}]
	f := (crossKM - ST[a]) / (ST[b] - ST[a])
	if da != 0 && ab != 0 && ab-da >= 0 && ab-da <= 900 {
		return da + (ab-da)*f, true
	}
	if ab != 0 {
		return ab - (1-f)*90, true
	}
	if bd := stamps[Key{b, "D"}]; bd != 0 {
		return (bd - 30) - (1-f)*90, true
	}
	return 0, false
}

func gateTrigger(cx, direction string) (Key, bool) {
	key := crossingProfileFor(cx).direction[direction].trigger
	return key, key != (Key{})
}

func gateTravel(a, b string) float64 { return math.Abs(CX[a]-CX[b]) * 1000 / gateMaxSpeed }
