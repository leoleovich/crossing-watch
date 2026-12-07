package main

import "testing"

func TestScoringSkipsImpossibleTimestampButKeepsRealLongErrors(t *testing.T) {
	const actual = int64(1796657340)
	q := NewTracker()
	q.score([]PredictionSample{
		{actual - 95, actual + 1800, actual + 90},
		{actual - 80, 2 * actual, actual},
	}, actual)
	if q.Stats.Validated != 1 || q.errorSum != 1800 || q.baselineErrorSum != 90 {
		t.Fatalf("must score the earlier valid pair, not the impossible one: %+v", q.Stats)
	}
	if h := q.horizonMetrics()[0]; h.Count != 1 || h.ModelMAE != 1800 || h.BaselineMAE != 90 {
		t.Fatalf("the same check should apply at fixed horizons: %+v", h)
	}
}
