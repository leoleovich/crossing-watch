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

// narrowDecision is what the narrow-join rule recorded for an opposing pair at one refresh.
type narrowDecision uint8

const (
	narrowApart    narrowDecision = iota + 1 // evaluated and kept apart
	narrowJoin                               // a narrow miss the rule joins (shown once a refresh confirms it)
	narrowOrdinary                           // joined under the ordinary rules
	narrowFaded                              // an ordinary join that became a narrow miss before its first closing began
)

// narrowState carries the narrow-join decisions between refreshes. prior holds the previous
// refresh's decision for each opposing pair (absent: not evaluated); stock collects this refresh's.
type narrowState struct {
	issue        float64
	prior, stock map[gateJoinPair]narrowDecision
	queueRank    gateJoinPair
	joined       map[gateJoinPair]bool // pairs the previous refresh's fit joined as one closure
}

// Keeping a closure joined across refreshes (CW-02, CW-03, CW-08). A pair whose join probability
// sits near the threshold otherwise alternates between one closure and two at successive refreshes
// while neither train's estimate moves.
const (
	gateKeepTheta   = 0.45  // join probability at which a pair shown as one closure stays one
	gateKeepLead    = 120.0 // s: only while the first closing is at least this far ahead
	gateKeepMaxLead = 900.0 // s: and no further ahead than this
)

// keepJoined reports whether a pair the previous refresh joined as one closure stays one: its join
// probability is at least gateKeepTheta, the estimates leave it no opening of the minimum length, the
// follower has no observed closing, and the first closing is between gateKeepLead and gateKeepMaxLead
// ahead. Near the crossing the stock rules decide, so a queued reopening the estimates support is still
// shown. Further out the spreads are wide enough that keeping a faded join hides real reopenings, so
// the stock rules decide there too.
func (n *narrowState) keepJoined(pair gateJoinPair, a, b gateCandidate, w GateWindow, pJoin float64, locked map[string]bool) bool {
	return n != nil && n.joined[pair] && !locked[b.id] && pJoin >= gateKeepTheta && b.amber-w.End < gateMinOpen &&
		a.amber > n.issue+gateKeepLead && a.amber <= n.issue+gateKeepMaxLead
}

// joinedPairs lists, in both orders, the pairs each crossing's fit joined as one two-train closure.
// Both orders, because two estimates that swap order between refreshes still describe one closure.
func joinedPairs(windows map[string][]GateWindow) map[string]map[gateJoinPair]bool {
	out := make(map[string]map[gateJoinPair]bool, len(windows))
	for cx, rows := range windows {
		pairs := map[gateJoinPair]bool{}
		for _, w := range rows {
			if !w.Unsupported && len(w.IDs) == 2 {
				pairs[gateJoinPair{w.IDs[0], w.IDs[1]}] = true
				pairs[gateJoinPair{w.IDs[1], w.IDs[0]}] = true
			}
		}
		out[cx] = pairs
	}
	return out
}

// confirm applies the refresh rule to a narrow miss of the pair (first train a, its cycle w) and
// records the decision. It reports whether the closure is shown joined now. A narrow miss is near
// even odds for any one refresh, so a new join is shown only once a second refresh repeats it. While
// the first closure is in progress (its amber passed, its fully-open still ahead), a closure the
// previous refresh already showed as one continues. An ordinary join that turns into a narrow miss
// before its first closing begins splits as in the stock fit and stays split until that closure is
// in progress, so a fading pair does not flicker back; from then on it is a new join.
func (n *narrowState) confirm(pair gateJoinPair, a gateCandidate, w GateWindow) bool {
	inProgress := a.amber <= n.issue && n.issue < w.End
	prior := n.prior[pair]
	switch {
	case !inProgress && (prior == narrowOrdinary || prior == narrowFaded):
		n.stock[pair] = narrowFaded
		return false
	case prior == narrowJoin || (inProgress && prior == narrowOrdinary):
		n.stock[pair] = narrowJoin
		return true
	}
	n.stock[pair] = narrowJoin
	return false
}

func (n *narrowState) record(pair gateJoinPair, d narrowDecision) {
	if n != nil {
		if _, done := n.stock[pair]; !done {
			n.stock[pair] = d
		}
	}
}

// closingAhead reports whether the first train's closing is still ahead of the issue. Without a
// refresh history (a direct fit) it counts as ahead.
func (n *narrowState) closingAhead(a gateCandidate) bool {
	return n == nil || a.amber > n.issue
}

// competingPair reports whether follower b, queued behind cycle w as the stock fit would queue it,
// would share its own cycle with the next opposing train under the ordinary join and observed-event
// rules (CW-02). rest holds the trains after b in amber order.
func competingPair(w GateWindow, b gateCandidate, rest []gateCandidate, p gateParams, theta float64, locked map[string]bool, allowHold bool) bool {
	if !allowHold || locked[b.id] || !validGateDirection(b.direction) {
		return false
	}
	b.amber = w.End + math.Max(gateMinOpen, p.reopen)
	if shift := b.amber + p.recloseLead - b.passage; shift > 0 {
		b.clear += shift
	}
	if b.clear-b.amber >= p.maxHold {
		return false
	}
	end := b.clear + p.release
	for k, c := range rest {
		sd := math.Hypot(b.sigma, c.sigma)
		if c.amber > end+3*sd+math.Abs(p.gap) {
			return false
		}
		if !validGateDirection(c.direction) || c.direction == b.direction {
			continue
		}
		margin := end + p.gap - c.amber
		pJoin := 0.0
		if sd > 0 {
			pJoin = 0.5 * (1 + math.Erf((margin/sd)/math.Sqrt2))
		} else if margin > 0 {
			pJoin = 1
		}
		observedOverlap := k == 0 && c.observedTriggerAmber && locked[c.id] &&
			c.amber >= b.amber && c.amber < end && c.passage >= b.amber+p.recloseLead
		switch {
		case pJoin < theta && !observedOverlap:
			return false
		case locked[c.id] && c.amber < b.amber && c.amber < w.End+gateMinOpen:
			return false // an observed closing inside the queued opening: not a supported pair
		case locked[c.id] && b.amber+p.recloseLead > c.passage:
			return false // an observed train cannot be held to share the cycle
		}
		return true
	}
	return false
}

func fitGateCycles(inputs []gateCandidate, p gateParams, theta float64, locked map[string]bool, allowHold bool, retry ...gateJoinPair) ([]GateWindow, map[string]float64) {
	return fitGateCyclesNarrow(inputs, p, theta, locked, allowHold, nil, retry...)
}

func fitGateCyclesNarrow(inputs []gateCandidate, p gateParams, theta float64, locked map[string]bool, allowHold bool, narrow *narrowState, retry ...gateJoinPair) ([]GateWindow, map[string]float64) {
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
	// Swap only an adjacent, same-direction unobserved pair whose modeled
	// amber and passage are both near ties. Never jump an intervening train.
	if narrow != nil && allowHold && narrow.queueRank.first != "" {
		for i := 1; i < len(rem); i++ {
			a, b := rem[i-1], rem[i]
			if a.id == narrow.queueRank.opposite && b.id == narrow.queueRank.first &&
				a.direction == b.direction && !locked[a.id] && !locked[b.id] &&
				!a.observedTriggerAmber && !b.observedTriggerAmber &&
				math.Abs(a.amber-b.amber) <= 60 && math.Abs(a.passage-b.passage) <= 60 {
				rem[i-1], rem[i] = b, a
				break
			}
		}
	}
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
			var considered gateJoinPair // the opposing pair this single-train cycle evaluated
			single := false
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
				// A narrow miss of the spread check between exactly two opposing trains
				// (CW-02, CW-03, CW-05): the next, not yet observed train's estimated first
				// amber comes no later than this train's estimated fully-open, so the
				// estimates leave the road no opening at all. Keep one continuous closure
				// (the duration check above still applies) instead of holding that train at
				// its signal behind the queued reopening. The miss is narrow only while at
				// least one of the two passages is timed within gateNarrowSpread; two wider
				// estimates cannot reliably tell a short reopening from none, so the queue
				// rule stands. Observed closings keep the rule above.
				narrowMiss := j == 0 && len(w.IDs) == 1 && !locked[b.id] && math.Min(a.sigma, b.sigma) <= gateNarrowSpread &&
					b.amber <= w.End && pJoin < theta && !observedOverlap && !stillOverlaps
				pair := gateJoinPair{a.id, b.id}
				if len(w.IDs) == 1 {
					considered, single = pair, true
				}
				keep := len(w.IDs) == 1 && pJoin < theta && !observedOverlap && !stillOverlaps && narrow.keepJoined(pair, a, b, w, pJoin, locked) &&
					!competingPair(w, b, rem[j+1:], p, theta, locked, allowHold)
				if keep {
					// The previous refresh joined this pair as one closure and the estimates still leave
					// no opening: keep it, as an ordinary join, rather than splitting it for one refresh.
					narrowMiss = false
				} else if narrowMiss && narrow.closingAhead(a) && competingPair(w, b, rem[j+1:], p, theta, locked, allowHold) {
					// Before the first closing begins, the exception does not take a follower
					// that would pair with the next opposing train under the ordinary rules:
					// the greedy fit would otherwise leave that train to queue on its own.
					narrowMiss = false
				} else if narrowMiss && narrow != nil {
					narrowMiss = narrow.confirm(pair, a, w)
				}
				if pJoin >= theta || observedOverlap || stillOverlaps || narrowMiss || keep {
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
					narrow.record(pair, narrowOrdinary) // a narrow join is already recorded
				}
				break // only the earliest candidate in the other direction can join
			}
			if single {
				narrow.record(considered, narrowApart)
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
