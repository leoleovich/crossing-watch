package native

import (
	"maps"
	"math"
	"slices"
)

type gateJoinPair struct{ first, opposite string }

type groupingHistory struct {
	issue     float64
	windows   map[string][]GateWindow
	estimates map[string]map[Key]Estimate
	holds     gateTimes
	evidence  map[string]map[Key]float64
	trains    map[string]groupingTrainEvidence
}

type groupingTrainEvidence struct {
	state, location string
	lat, lon        float64
	detail          int64
}

func groupingEvidence(t Train) groupingTrainEvidence {
	return groupingTrainEvidence{t.State, t.LastLocation, t.ReportedLat, t.ReportedLon, t.LastDetail}
}

type groupingRetry struct {
	crossing  string
	pair      gateJoinPair
	following string
	start     float64
}

// A small refresh can swap which southbound train shares an opposing train's
// closure and erase an otherwise plausible reopening. Reconsider the previous
// pair only for this exact three-member transition. Re-solve the whole route
// from current evidence, rather than copying the old closure or old ETAs.
func (old groupingHistory) retry(in GateInput, current map[string][]GateWindow, byID map[string]Train) (groupingRetry, bool) {
	if old.issue == 0 || in.Issue <= old.issue || in.Issue-old.issue > 90 {
		return groupingRetry{}, false
	}
	for _, cx := range CrossingOrder {
		before, after := old.windows[cx], current[cx]
		k := Key{Code: "cx", Event: cx}
		for i := 0; i+1 < len(before); i++ {
			first, next := before[i], before[i+1]
			if first.Unsupported || next.Unsupported || len(first.IDs) != 2 || len(next.IDs) != 1 || next.Start-first.End < gateMinOpen || next.Start-first.End > 90 {
				continue
			}
			a, b, c := first.IDs[0], first.IDs[1], next.IDs[0]
			if a == b || b == c || a == c || !validGateDirection(in.Directions[a]) || !validGateDirection(in.Directions[b]) ||
				in.Directions[a] == in.Directions[b] || in.Directions[a] != in.Directions[c] ||
				byID[a].Kind != "Train" || byID[b].Kind != "DART" || byID[c].Kind != "DART" {
				continue
			}
			oldA, oldAOK := old.estimates[a][k]
			oldB, oldBOK := old.estimates[b][k]
			oldC, oldCOK := old.estimates[c][k]
			aNow, aOK := in.Forecasts[a][k]
			bNow, bOK := in.Forecasts[b][k]
			cNow, cOK := in.Forecasts[c][k]
			if !oldAOK || !oldBOK || !oldCOK || !aOK || !bOK || !cOK ||
				math.Abs(aNow[0]-oldA[0]) > 30 || math.Abs(bNow[0]-oldB[0]) > 30 ||
				math.Abs(cNow[0]-oldC[0]) > 15 || old.holds[cx][c]-cNow[0] < 60 || old.holds[cx][c]-cNow[0] > 180 ||
				aNow[0] <= in.Issue || bNow[0] <= in.Issue || cNow[0] <= in.Issue ||
				old.trains[c] != groupingEvidence(byID[c]) || !maps.Equal(old.evidence[c], in.Stamps[c]) ||
				!hasSameApproachEvidence(old.estimates[c], in, c, cx) {
				continue
			}
			for j := 0; j+1 < len(after); j++ {
				a1, a2 := after[j], after[j+1]
				if a1.Unsupported || a2.Unsupported || !slices.Equal(a1.IDs, []string{a}) ||
					len(a2.IDs) != 2 || !slices.Contains(a2.IDs, b) || !slices.Contains(a2.IDs, c) ||
					a2.Start > in.Issue+900 {
					continue
				}
				return groupingRetry{cx, gateJoinPair{a, b}, c, a1.Start}, true
			}
		}
	}
	return groupingRetry{}, false
}

// For the train that would otherwise lose its hold, the estimated closing
// trigger must agree with the prior issue. A confirmed trigger is not movable.
func hasSameApproachEvidence(before map[Key]Estimate, in GateInput, id, cx string) bool {
	key, ok := gateTrigger(cx, in.Directions[id])
	if !ok {
		return false
	}
	prior, a := before[key]
	now, b := in.Forecasts[id][key]
	return a && b && prior[0] == now[0] && in.Stamps[id][key] == 0
}

func (r groupingRetry) accepts(candidate map[string][]GateWindow, held gateTimes, in GateInput) bool {
	ws := candidate[r.crossing]
	passage := in.Forecasts[r.following][Key{Code: "cx", Event: r.crossing}][0]
	delay := held[r.crossing][r.following] - passage
	if delay < 60 || delay > 180 {
		return false
	}
	for i := 0; i+1 < len(ws); i++ {
		a, b := ws[i], ws[i+1]
		if !a.Unsupported && !b.Unsupported && a.Start == r.start && slices.Equal(a.IDs, []string{r.pair.first, r.pair.opposite}) &&
			slices.Equal(b.IDs, []string{r.following}) && b.Start-a.End >= gateMinOpen && b.Start-a.End <= 90 {
			return true
		}
	}
	return false
}
