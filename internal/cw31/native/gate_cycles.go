package native

import (
	"math"
	"sort"
)

type gateCandidate struct {
	id                           string
	amber, clear, passage, sigma float64
	direction                    string
	observedTriggerAmber         bool
}

func fitGateCycles(inputs []gateCandidate, p gateParams, theta float64, locked map[string]bool, allowHold bool, retry ...gateJoinPair) ([]GateWindow, map[string]float64) {
	rem := append([]gateCandidate(nil), inputs...)
	sort.Slice(rem, func(i, j int) bool {
		a, b := rem[i], rem[j]
		if a.amber != b.amber {
			return a.amber < b.amber
		}
		if a.clear != b.clear {
			return a.clear < b.clear
		}
		return a.id < b.id
	})
	out := make([]GateWindow, 0, len(rem))
	held := make(map[string]float64)
	direction := make(map[string]string, len(inputs))
	for _, c := range inputs {
		direction[c.id] = c.direction
	}
	for len(rem) > 0 {
		a := rem[0]
		rem = rem[1:]
		orig, conflict := a, -1
		if len(out) > 0 {
			prev := &out[len(out)-1]
			if a.amber < prev.End+gateMinOpen {
				if locked[a.id] || !allowHold {
					out = unavailableBecause(out, a, p.release, unavailableReason(*prev, a, locked[a.id], direction))
					continue
				}
				a.amber = prev.End + math.Max(gateMinOpen, p.reopen)
				if shift := a.amber + p.recloseLead - a.passage; shift > 0 {
					held[a.id] = a.passage + shift
					a.clear += shift
				}
			}
		}
		w := GateWindow{Start: a.amber, End: a.clear + p.release, IDs: []string{a.id}}
		if validGateDirection(a.direction) && a.clear-a.amber < p.maxHold {
			for j, b := range rem {
				sd := math.Hypot(a.sigma, b.sigma)
				if b.amber > w.End+3*sd+math.Abs(p.gap) {
					break
				}
				if !validGateDirection(b.direction) || b.direction == a.direction {
					continue
				}
				margin := w.End + p.gap - b.amber
				pJoin := 0.0
				if sd > 0 {
					pJoin = 0.5 * (1 + math.Erf((margin/sd)/math.Sqrt2))
				} else if margin > 0 {
					pJoin = 1
				}
				// A plausible observed trigger before the first release already fixes
				// the second closing inside this cycle. Do not lose that evidence
				// to the uncertainty threshold for an unobserved approach.
				observedOverlap := j == 0 && b.observedTriggerAmber && locked[b.id] &&
					b.amber >= w.Start && b.amber < w.End && b.passage >= a.amber+p.recloseLead
				// Even on a retry, an old pairing is eligible only if
				// the current nominal closing overlaps the other closure.
				stillOverlaps := len(retry) > 0 && retry[0] == (gateJoinPair{a.id, b.id}) &&
					allowHold && !locked[a.id] && !locked[b.id] && b.amber < w.End
				if pJoin >= theta || observedOverlap || stillOverlaps {
					if b.amber < a.amber { // held cycle: the partner's amber precedes the queued reopening end
						if b.amber >= out[len(out)-1].End+gateMinOpen {
							a.amber, w.Start = b.amber, b.amber // the opening still lasts gateMinOpen
						} else if locked[b.id] || !allowHold {
							conflict = j // an observed closing inside the opening: never shown open
							break
						}
					}
					if shift := a.amber + p.recloseLead - b.passage; shift > 0 {
						if locked[b.id] || !allowHold {
							break
						}
						held[b.id] = b.passage + shift
						b.clear += shift
					}
					copy(rem[j:], rem[j+1:])
					rem = rem[:len(rem)-1]
					w.IDs = append(w.IDs, b.id)
					w.End = math.Max(w.End, b.clear+p.release)
				}
				break // only the earliest candidate in the other direction can join
			}
		}
		if conflict >= 0 {
			// The confirmed partner joins the previous cycle as one unsupported span
			// (CW-05: never asserted open); the held train queues again behind it.
			b := rem[conflict]
			rem = append(rem[:conflict], rem[conflict+1:]...)
			reason := gateReasonQueuedOpening
			if !locked[b.id] {
				reason = gateReasonNoHold
			} else if !b.observedTriggerAmber {
				reason = gateReasonRouteLocked
			}
			out = unavailableBecause(out, b, p.release, reason)
			delete(held, a.id)
			rem = append([]gateCandidate{orig}, rem...)
			continue
		}
		out = append(out, w)
	}
	return out, held
}

// Why the solver withheld a road estimate for a span (CW-05). These trace a hidden train to the
// rule that kept it out of a supported cycle; they never change the forecast.
const (
	gateReasonFullCycle      = "observed-closing-in-full-cycle"
	gateReasonSameDirection  = "observed-closing-in-same-direction-cycle"
	gateReasonUnderMinimum   = "observed-closing-under-minimum-opening"
	gateReasonBehindSpan     = "observed-closing-behind-unavailable-span"
	gateReasonQueuedOpening  = "observed-closing-in-queued-opening"
	gateReasonRouteLocked    = "route-locked-without-confirmed-amber"
	gateReasonNoHold         = "closing-in-previous-cycle-without-holds"
	gateReasonQueueUnsettled = "queue-unresolved"
)

// unavailableReason names the rule that kept follower a out of the previous cycle prev.
func unavailableReason(prev GateWindow, a gateCandidate, routeLocked bool, direction map[string]string) string {
	switch {
	case !routeLocked:
		return gateReasonNoHold
	case !a.observedTriggerAmber:
		return gateReasonRouteLocked
	case prev.Unsupported:
		return gateReasonBehindSpan
	case len(prev.IDs) >= 2:
		return gateReasonFullCycle
	case len(prev.IDs) == 1 && direction[prev.IDs[0]] == a.direction:
		return gateReasonSameDirection
	}
	return gateReasonUnderMinimum
}

// unavailableBecause is unavailableWith that records why the span was withheld. A span that was
// already unavailable keeps its first cause.
func unavailableBecause(windows []GateWindow, a gateCandidate, release float64, reason string) []GateWindow {
	out := unavailableWith(windows, a, release)
	if last := len(out) - 1; out[last].Reason == "" {
		out[last].Reason = reason
	}
	return out
}

// unavailableWith includes the conflicting closing in the unavailable span.
// A queued cycle can have moved later than a following train's earlier amber.
// If retreating the start consumes a preceding opening, merge that span as
// well rather than imply any gap shorter than the supported minimum.
func unavailableWith(windows []GateWindow, a gateCandidate, release float64) []GateWindow {
	last := len(windows) - 1
	w := windows[last]
	w.Start = math.Min(w.Start, a.amber)
	w.End = math.Max(w.End, a.clear+release)
	w.IDs = append(w.IDs, a.id)
	w.Unsupported = true
	for last > 0 && w.Start-windows[last-1].End < gateMinOpen {
		last--
		prev := windows[last]
		w.Start = math.Min(w.Start, prev.Start)
		w.End = math.Max(w.End, prev.End)
		w.IDs = append(prev.IDs, w.IDs...)
	}
	windows[last] = w
	return windows[:last+1]
}
