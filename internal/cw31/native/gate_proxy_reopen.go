package native

import (
	"crossingwatch/internal/corridor"
	"math"
	"sort"
)

// A station event is a proxy for the warning, not a sensor at the barrier.
// Consider a queued reopening only for an isolated opposing pair, very close
// to the earlier passage, when the second independently projected passage
// leaves ample warning time after an ordinary reopening. No passage is moved.
func (p preparedGate) reconcileProxyReopening(cx string, rows []gateCandidate) []gateCandidate {
	params := p.params[cx]
	sort.Slice(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if a.amber != b.amber {
			return a.amber < b.amber
		}
		if a.clear != b.clear {
			return a.clear < b.clear
		}
		return a.id < b.id
	})
	for i := 0; i+1 < len(rows); i++ {
		a, b := rows[i], &rows[i+1]
		if !validGateDirection(a.direction) || !validGateDirection(b.direction) || a.direction == b.direction ||
			trainKind(serviceCode(a.id)) != "DART" || trainKind(serviceCode(b.id)) != "DART" ||
			!p.recentApproachProxy(cx, *b) || p.seen[cx][b.id] || a.sigma > 30 || b.sigma > 60 {
			continue
		}
		if !p.recentFirstPassage(cx, a) {
			continue
		}
		release := a.clear + params.release
		if release < p.in.Issue-60 || release > p.in.Issue+90 || b.amber > release || release-b.amber > gateMinOpen {
			continue
		}
		// Confirmed opposing approach inside the first modeled closure is
		// positive continuity evidence. A leisurely future passage alone
		// does not establish that the gates opened.
		if p.seen[cx][a.id] && b.observedTriggerAmber {
			continue
		}
		start := release + math.Max(gateMinOpen, params.reopen)
		if b.passage-start < gateMinLead+gateNarrowSpread {
			continue
		}
		if i > 0 && rows[i-1].clear+params.release+gateMinOpen > a.amber {
			continue
		}
		if i+2 < len(rows) && rows[i+2].amber < b.clear+params.release+gateMinOpen {
			continue
		}
		b.amber = start
		// The proxy did not observe an actual closure at this crossing.
		b.observedTriggerAmber = false
		i++
	}
	return rows
}

// Before the proxy departure is reported, permit only a tightly estimated
// approach backed by recent actual movement of this same service.
func (p preparedGate) recentApproachProxy(cx string, b gateCandidate) bool {
	if b.observedTriggerAmber {
		return true
	}
	if p.estimatedTrigger[cx][b.id] <= 0 || b.sigma > 30 {
		return false
	}
	for _, at := range p.in.Stamps[b.id] {
		if at <= p.in.Issue && at >= p.in.Issue-180 && at > 0 {
			return true
		}
	}
	return false
}

// A predicted first release requires its adjacent approach departure. A
// distant station trigger alone can substantially underestimate the first
// train's crossing passage while it waits at the intervening platform.
func (p preparedGate) recentFirstPassage(cx string, a gateCandidate) bool {
	if p.seen[cx][a.id] {
		return true
	}
	station, _, ok := corridor.Bracket(a.direction, CX[cx], orderedKeys(ST))
	if !ok {
		return false
	}
	at := p.in.Stamps[a.id][Key{Code: station, Event: "D"}]
	return at > 0 && at <= p.in.Issue && at >= p.in.Issue-120 && a.passage >= at
}
