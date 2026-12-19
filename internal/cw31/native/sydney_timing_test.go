package native

import (
	"reflect"
	"testing"
)

func TestSydneyDepartureStartPreservesShortReopening(t *testing.T) {
	id := "E-experiment"
	in := GateInput{Issue: 800, Directions: map[string]string{id: "S"}, Forecasts: map[string]map[Key]Estimate{
		id: {{"cx", "sydney"}: {1000}},
	}}
	original := []GateWindow{{Start: 855, End: 1025, IDs: []string{id}}, {Start: 1052, End: 1190, IDs: []string{"opposing"}}}
	trial := append([]GateWindow(nil), original...)
	trySydneyDepartureStart(in, trial, func(string) float64 { return 920 })
	if trial[0].Start != 930 || trial[0].End != original[0].End || !reflect.DeepEqual(trial[0].IDs, original[0].IDs) || !reflect.DeepEqual(trial[1], original[1]) {
		t.Fatalf("expected only first start to move, without shrinking or hiding reopening: %+v", trial)
	}
	blocked := append([]GateWindow(nil), original...)
	blocked[0].Unsupported = true
	trySydneyDepartureStart(in, blocked, func(string) float64 { return 920 })
	if blocked[0].Start != 855 {
		t.Fatal("unavailable span was shifted")
	}
}

func TestSydneyTrialDoesNotReopenForSameImminentTrain(t *testing.T) {
	id := "E-experiment"
	s := sydneyPublished{at: 800, byID: map[string]sydneySeenCycle{id: {790, 1030, 1000}}}
	stock := []GateWindow{{Start: 850, End: 1030, IDs: []string{id}}}
	guard := []GateWindow{{Start: 920, End: 1030, IDs: []string{id}}}
	cross := map[string]map[Key]Estimate{id: {{"cx", "sydney"}: {1000}}}
	s.protect(900, 0, stock, guard, cross, nil, "sydney")
	if guard[0].Start != 850 {
		t.Fatal("trial would falsely reopen a previously active closure")
	}
	stock[0].Start = 910
	guard[0].Start = 920
	s.protect(900, 0, stock, guard, cross, nil, "sydney")
	if guard[0].Start != 920 {
		t.Fatal("stock itself reopened; guard must not veto an existing correction")
	}
}
