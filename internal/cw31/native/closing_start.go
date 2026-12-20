package native

import (
	"math"
	"strings"
)

type closingEstimate func(string, Key) Estimate

func closingSignal(in GateInput, t Train, m closingMarker, offset int, proposed float64, estimate closingEstimate) (float64, bool) {
	if m.boardStatus != "" {
		best, s := 0.0, 0.0
		for _, b := range t.Boards {
			at, seen := float64(b.ExpectedArrival)+float64(offset), float64(b.Seen)+float64(offset)
			if b.Station != m.key.Code || !strings.EqualFold(strings.TrimSpace(b.LastLocation), m.boardStatus) ||
				b.Seen <= 0 || seen > in.Issue || in.Issue-seen > m.boardMaxAge || seen <= best || b.ExpectedArrival <= 0 || at < in.Issue || at >= proposed {
				continue
			}
			best, s = seen, at
		}
		return s + m.offset, best != 0
	}
	if v := in.Stamps[t.ID][m.key]; v > 0 && v <= in.Issue {
		return v + m.offset, true
	}
	res := in.Forecasts[t.ID][m.key][0]
	if res == 0 && estimate != nil {
		res = estimate(t.ID, m.key)[0]
	}
	return res + m.offset, res != 0
}

// Refine only a supported closure, staying outside grouping and passage estimation.
// The existing cycle's earliest member lead is reconciled to its start. Candidate
// starts are computed for each member independently, then take the earliest.
func (profile crossingProfile) refineClosingStarts(in GateInput, cx string, windows []GateWindow, trains map[string]Train,
	offset int, held map[string]float64, estimate closingEstimate) {
	if len(profile.direction["N"].closing) == 0 && len(profile.direction["S"].closing) == 0 {
		return
	}
	params := crossingGateParams(cx, in.Over)
	for i := range windows {
		w := &windows[i]
		if w.Unsupported || len(w.IDs) == 0 || w.End <= in.Issue {
			continue
		}
		// Do not change starts for a cycle containing a seen passage or observed trigger.
		earliest := math.Inf(1)
		valid := true
		for _, id := range w.IDs {
			d := in.Directions[id]
			t := in.Forecasts[id][Key{Code: "cx", Event: cx}][0]
			if held[id] > 0 {
				t = held[id]
			}
			_, seen := VisiblePassage(d, cx, in.Stamps[id])
			k, trigger := gateTrigger(cx, d)
			if t <= in.Issue || seen || (trigger && in.Stamps[id][k] > 0) {
				valid = false
				break
			}
			earliest = math.Min(earliest, t-params.lead)
		}
		if !valid {
			continue
		}
		delta := w.Start - earliest
		result := math.Inf(1)
		for _, id := range w.IDs {
			t := trains[id]
			d := in.Directions[id]
			pass := in.Forecasts[id][Key{Code: "cx", Event: cx}]
			eta := pass[0]
			if held[id] > 0 {
				eta = held[id]
			}
			start := eta - params.lead + delta
			rule, ok := profile.closingPolicyFor(d, t.Kind)
			if ok && start < in.Issue+rule.lookahead &&
				(!rule.futureOnly || start > in.Issue) &&
				(rule.previousGap == 0 || i == 0 || w.Start-windows[i-1].End >= rule.previousGap) &&
				(rule.followingGap == 0 || i+1 == len(windows) || windows[i+1].Start-w.End >= rule.followingGap) {
				if proposed, found := closingSignal(in, t, rule.marker, offset, start, estimate); found && proposed < eta && w.End >= eta {
					cap := start + rule.maxDelay
					if rule.minPassageLead > 0 {
						cap = math.Min(cap, eta-rule.minPassageLead)
					}
					if rule.earlyPassageBuffer > 0 && pass[1] > 0 {
						cap = math.Min(cap, pass[1]-rule.earlyPassageBuffer)
					}
					if cap < start && rule.maxAdvance == 0 {
						cap = start
					}
					start = math.Max(start-rule.maxAdvance, math.Min(proposed, cap))
				}
			}
			result = math.Min(result, start)
		}
		if i > 0 {
			// Allow no new sub-minimum openings and preserve an existing infeasible edge.
			result = math.Max(result, math.Min(w.Start, windows[i-1].End+gateMinOpen))
		}
		if result < w.End {
			w.Start = result
		}
	}
}
