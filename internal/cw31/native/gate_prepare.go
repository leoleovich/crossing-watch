package native

import (
	"math"
)

type gateTimes map[string]map[string]float64
type gateSets map[string]map[string]bool

func newGateTimes() gateTimes {
	out := make(gateTimes, len(CrossingOrder))
	for _, cx := range CrossingOrder {
		out[cx] = make(map[string]float64)
	}
	return out
}

func newGateSets() gateSets {
	out := make(gateSets, len(CrossingOrder))
	for _, cx := range CrossingOrder {
		out[cx] = make(map[string]bool)
	}
	return out
}

type preparedGate struct {
	in                                                                            GateInput
	ids                                                                           []string
	base                                                                          gateTimes
	closingBase                                                                   gateTimes
	observed, seen, locked                                                        gateSets
	params                                                                        map[string]gateParams
	sigma, knownTrigger, estimatedTrigger, knownRearArrival, estimatedRearArrival gateTimes
	narrowStock                                                                   map[string]map[gateJoinPair]narrowDecision
}

func prepareGate(in GateInput) preparedGate {
	p := preparedGate{in: in, ids: orderedKeys(in.Directions), base: newGateTimes(), closingBase: newGateTimes(), observed: newGateSets(),
		seen: newGateSets(), locked: newGateSets(), params: make(map[string]gateParams, len(CrossingOrder)),
		sigma: newGateTimes(), knownTrigger: newGateTimes(), estimatedTrigger: newGateTimes(),
		knownRearArrival: newGateTimes(), estimatedRearArrival: newGateTimes(),
		narrowStock: make(map[string]map[gateJoinPair]narrowDecision, len(CrossingOrder))}
	for _, cx := range CrossingOrder {
		p.params[cx] = crossingGateParams(cx, in.Over)
		profile := crossingProfileFor(cx)
		for _, id := range p.ids {
			if allowed, carried := in.CarryCrossings[id]; carried && !allowed[cx] {
				continue
			}
			dn := in.Directions[id]
			st := in.Stamps[id]
			fc := in.Forecasts[id]
			t, seen := VisiblePassage(dn, cx, st)
			if seen {
				p.observed[cx][id] = true
				p.seen[cx][id] = true
			}
			if key, has := gateTrigger(cx, dn); has {
				if v, ok := st[key]; ok {
					p.observed[cx][id] = true
					p.knownTrigger[cx][id] = v
				} else if x, ok := fc[key]; ok {
					p.estimatedTrigger[cx][id] = x[0]
				}
			}
			sigma := 5.0
			if !seen {
				q, ok := fc[Key{Code: "cx", Event: cx}]
				if !ok {
					continue
				}
				t = q[0]
				sigma = gateSpread(q)
			}
			if t < in.Issue-900 || t > in.Issue+3600 {
				continue
			}
			p.base[cx][id] = t
			// Downstream board agreement corroborates the passage/release
			// correction, not a later unobserved barrier trigger. Preserve
			// a compatible stock onset reference only for a small positive
			// source-clock shift. An actual trigger or passage always wins.
			if !seen && p.knownTrigger[cx][id] == 0 {
				ref := in.closingReference[id]
				if old, ok := ref[Key{Code: "cx", Event: cx}]; ok && validOnsetReference(old[0], t) {
					p.closingBase[cx][id] = old[0]
					if k, has := gateTrigger(cx, dn); has && p.estimatedTrigger[cx][id] > 0 {
						if q, ok := ref[k]; ok && validOnsetReference(q[0], p.estimatedTrigger[cx][id]) {
							p.estimatedTrigger[cx][id] = q[0]
						}
					}
				}
			}
			p.sigma[cx][id] = sigma
			if rule := profile.direction[dn].rear; rule.applies(id) {
				if at, ok := st[rule.marker]; ok {
					if at != 0 {
						p.knownRearArrival[cx][id] = at
					}
				} else if in.PredictEvent != nil {
					if at, ok := in.PredictEvent(id, rule.marker); ok && at != 0 {
						p.estimatedRearArrival[cx][id] = at
					}
				}
			}
		}
	}
	for _, id := range p.ids {
		seq := gateRoute(in.Directions[id])
		last := -1
		for i, cx := range seq {
			if p.observed[cx][id] {
				last = i
			}
		}
		for i := 0; i <= last; i++ {
			p.locked[seq[i]][id] = true
		}
	}
	return p
}

func (p preparedGate) crossing(cx string, late map[string]float64, allowHold bool) ([]GateWindow, map[string]float64) {
	s := p.params[cx]
	profile := crossingProfileFor(cx)
	rows := make([]gateCandidate, 0, len(p.base[cx]))
	for _, id := range p.ids {
		base, ok := p.base[cx][id]
		if !ok {
			continue
		}
		dn := p.in.Directions[id]
		delay := late[id]
		if p.seen[cx][id] {
			delay = 0
		}
		t := base + delay
		amber := t - s.lead
		if r := p.closingBase[cx][id]; r > 0 {
			amber = r + delay - s.lead
		}
		observedTriggerAmber := false
		if event, ok := p.knownTrigger[cx][id]; ok {
			// An observed trigger fixes the closing (CW-07): settle pushes the passage to at
			// least gateMinLead after it, so the closing no longer follows passage refreshes.
			amber = triggerStart(event, dn, base, t, s)
			observedTriggerAmber = math.Abs(amber-(event+triggerOffset(dn, s))) < gateSettleEps && amber <= p.in.Issue
		} else if event, ok := p.estimatedTrigger[cx][id]; ok {
			amber = triggerStart(event+delay, dn, t, t, s)
		}
		clear := t
		rear := profile.direction[dn].rear.clearance
		if a, ok := p.knownRearArrival[cx][id]; ok {
			clear = math.Max(t, a+rear)
		} else if a, ok := p.estimatedRearArrival[cx][id]; ok {
			clear = math.Max(t, a+delay+rear)
		}
		rows = append(rows, gateCandidate{id: id, amber: amber, clear: clear, passage: t, sigma: p.sigma[cx][id], direction: dn, observedTriggerAmber: observedTriggerAmber})
	}
	rows = p.reconcileProxyReopening(cx, rows)
	// The last pass for a crossing is the one returned, so its narrow-join decisions replace earlier ones.
	stock := map[gateJoinPair]narrowDecision{}
	p.narrowStock[cx] = stock
	narrow := &narrowState{issue: p.in.Issue, prior: p.in.narrowPrior[cx], stock: stock, joined: p.in.narrowJoined[cx], queueRank: p.in.queueRank}
	return fitGateCyclesNarrow(rows, s, p.in.Theta, p.locked[cx], allowHold, narrow, p.in.joinRetry[cx])
}

// triggerStart is the closing implied by a trigger event. A trigger more than
// gateMaxLead before passage is suspect (for example a station stamp that is
// later revised), so the closing follows passage. latest is the passage used for
// the gateMinLead bound.
func triggerStart(event float64, direction string, passage, latest float64, p gateParams) float64 {
	return math.Min(math.Max(event+triggerOffset(direction, p), passage-gateMaxLead), latest-gateMinLead)
}

func triggerOffset(direction string, p gateParams) float64 {
	if direction == "N" {
		return p.triggerN
	}
	return p.triggerS
}

// The source-clock correction itself is bounded to ten seconds. A larger
// trajectory change may include different route evidence/holds and must
// not be treated as a shift of the same closing-marker estimate.
func validOnsetReference(stock, trial float64) bool {
	return finite(stock) && finite(trial) && stock > 0 && trial > stock && trial-stock <= 10
}
