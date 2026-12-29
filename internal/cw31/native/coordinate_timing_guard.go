package native

import (
	"math"
	"slices"
)

// A corroborated inferred clock can shift by at most ten seconds. It is
// insufficient evidence, by itself, to move an already supported future
// passage by over half a minute through a different route/grouping solution.
// This comparison is between two fits of the SAME issue, not a cap on
// real changes from successive feed observations.
const coordinateMaxPassageDisplacement = 30.0

func coordinatePreservesPassageTiming(issue float64, before, after GateInput,
	oldWindows, newWindows map[string][]GateWindow, oldHeld, newHeld map[string]map[string]float64) bool {
	visible := func(rows []GateWindow) map[string]bool {
		out := make(map[string]bool)
		for _, w := range rows {
			if w.Unsupported || !finite(w.Start) || !finite(w.End) || w.End <= issue || w.Start >= issue+1800 {
				continue
			}
			for _, id := range w.IDs {
				out[id] = true
			}
		}
		return out
	}
	for _, cx := range CrossingOrder {
		newMembers := visible(newWindows[cx])
		for id := range visible(oldWindows[cx]) {
			if !newMembers[id] {
				continue // the separate coverage guard handles lost members
			}
			a, aok := coordinateVisiblePassage(before, oldHeld, cx, id)
			b, bok := coordinateVisiblePassage(after, newHeld, cx, id)
			if aok && bok && (a > issue || b > issue) && math.Abs(a-b) > coordinateMaxPassageDisplacement {
				return false
			}
		}
	}
	return true
}

func coordinateVisiblePassage(in GateInput, held map[string]map[string]float64, cx, id string) (float64, bool) {
	if v, ok := VisiblePassage(in.Directions[id], cx, in.Stamps[id]); ok {
		return v, true
	}
	if v, ok := held[cx][id]; ok {
		return v, finite(v)
	}
	v, ok := in.Forecasts[id][Key{Code: "cx", Event: cx}]
	return v[0], ok && finite(v[0])
}

// A small inferred clock change for the currently active cycle does not provide
// new evidence for a separate, unchanged approaching train's closing. If
// the only boundary change in that next cycle is the preceding release
// shift copied through a short planned reopening, retain the whole
// independently feasible stock fit. Never edit the published gap alone.
func coordinatePreservesAdjacentOnset(issue float64, before, after GateInput,
	oldWindows, newWindows map[string][]GateWindow, oldHeld, newHeld map[string]map[string]float64) bool {
	const secondTolerance = .5
	for _, cx := range CrossingOrder {
		old, new := oldWindows[cx], newWindows[cx]
		for i := 1; i < len(old); i++ {
			oa, ob := old[i-1], old[i]
			gap := ob.Start - oa.End
			if oa.Unsupported || ob.Unsupported || len(oa.IDs) == 0 || len(ob.IDs) == 0 ||
				oa.Start > issue || oa.End <= issue || ob.Start >= issue+1800 || gap < gateMinOpen-gateSettleEps || gap > 60+gateSettleEps {
				continue
			}
			for j := 1; j < len(new); j++ {
				na, nb := new[j-1], new[j]
				if na.Unsupported || nb.Unsupported || !slices.Equal(oa.IDs, na.IDs) || !slices.Equal(ob.IDs, nb.IDs) {
					continue
				}
				delta := nb.Start - ob.Start
				if math.Abs(delta) < secondTolerance || math.Abs(delta-(na.End-oa.End)) >= secondTolerance ||
					math.Abs(nb.End-ob.End) >= secondTolerance {
					continue
				}
				unchanged := true
				for _, id := range ob.IDs {
					p, pok := coordinateVisiblePassage(before, oldHeld, cx, id)
					q, qok := coordinateVisiblePassage(after, newHeld, cx, id)
					if !pok || !qok || math.Abs(p-q) >= secondTolerance {
						unchanged = false
						break
					}
					if key, ok := gateTrigger(cx, before.Directions[id]); ok {
						a, aok := before.Forecasts[id][key]
						b, bok := after.Forecasts[id][key]
						if aok != bok || aok && math.Abs(a[0]-b[0]) >= secondTolerance {
							unchanged = false
							break
						}
					}
				}
				if unchanged {
					return false
				}
			}
		}
	}
	return true
}

// Rejecting the inferred correction is itself a fallback. It must not
// erase a supported member elsewhere on the route that the corrected
// fit currently retains. Use the same serialized coverage test in reverse
// before preferring the stock fit solely for onset stability.
func coordinateRejectsAdjacentOnset(issue float64, offset int, before, after GateInput,
	oldWindows, newWindows map[string][]GateWindow, oldHeld, newHeld map[string]map[string]float64) bool {
	return !coordinatePreservesAdjacentOnset(issue, before, after, oldWindows, newWindows, oldHeld, newHeld) &&
		retryPreservesCoverage(issue, offset, newWindows, oldWindows) &&
		coordinatePreservesFuturePassages(issue, offset, after, before, newWindows, oldWindows, newHeld, oldHeld)
}

// A covered active road window is not the same as a covered future
// passage. An onset-only fallback cannot move a supported, in-chart
// passage to the already-passed or out-of-chart side of a serialized
// boundary. Both fits use identical actual evidence. Compare the same
// rounded seconds and passage precedence as the output serializer.
func coordinatePreservesFuturePassages(issue float64, offset int, before, after GateInput,
	oldWindows, newWindows map[string][]GateWindow, oldHeld, newHeld map[string]map[string]float64) bool {
	epoch := forecastWallSecond(issue, offset)
	cut := epoch + 30*60
	future := func(in GateInput, held map[string]map[string]float64, cx string, windows []GateWindow) map[string]bool {
		out := make(map[string]bool)
		for _, w := range windows {
			if w.Unsupported || !finite(w.Start) || !finite(w.End) || forecastWallSecond(w.End, offset) <= epoch || forecastWallSecond(w.Start, offset) >= cut {
				continue
			}
			for _, id := range w.IDs {
				if t, ok := coordinateVisiblePassage(in, held, cx, id); ok && finite(t) {
					eta := forecastWallSecond(t, offset)
					if eta > epoch && eta <= cut {
						out[id] = true
					}
				}
			}
		}
		return out
	}
	for _, cx := range CrossingOrder {
		newFuture := future(after, newHeld, cx, newWindows[cx])
		for id := range future(before, oldHeld, cx, oldWindows[cx]) {
			if !newFuture[id] {
				return false
			}
		}
	}
	return true
}
