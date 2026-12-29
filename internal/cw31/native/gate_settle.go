package native

import (
	"math"
	"sort"
)

// triggerFloor is the earliest passage consistent with an observed trigger: the
// train passes no sooner than gateMinLead after the closing that trigger fixes.
func (p preparedGate) triggerFloor(cx, id string) (float64, bool) {
	event, ok := p.knownTrigger[cx][id]
	if !ok || p.seen[cx][id] {
		return 0, false
	}
	return event + triggerOffset(p.in.Directions[id], p.params[cx]) + gateMinLead, true
}

func (p preparedGate) pull() gateTimes {
	pull := newGateTimes()
	for _, id := range p.ids {
		seq := gateRoute(p.in.Directions[id])
		next, nextCX := 0.0, ""
		for i := len(seq) - 1; i >= 0; i-- {
			cx := seq[i]
			base, ok := p.base[cx][id]
			if !ok {
				continue
			}
			if p.observed[cx][id] || !p.locked[cx][id] {
				nextCX = ""
				if p.observed[cx][id] && base >= p.in.Issue {
					next, nextCX = base, cx
				}
				continue
			}
			if nextCX != "" {
				target := math.Max(next-gateTravel(cx, nextCX), p.in.Issue)
				if base > target {
					pull[cx][id] = target - base
				}
				next, nextCX = base+pull[cx][id], cx
			}
		}
	}
	return pull
}

func (p preparedGate) settle(allowHold bool) (map[string][]GateWindow, gateTimes, bool) {
	late := p.pull()
	headway := newGateTimes()
	for pass := 0; pass < gateMaxPasses; pass++ {
		out := make(map[string][]GateWindow, len(CrossingOrder))
		held, eff, next := newGateTimes(), newGateTimes(), newGateTimes()
		for _, cx := range CrossingOrder {
			out[cx], held[cx] = p.crossing(cx, late[cx], allowHold)
			for id, v := range late[cx] {
				next[cx][id] = v
			}
			for id, t := range p.base[cx] {
				d := late[cx][id]
				if h, ok := held[cx][id]; ok {
					d = h - t
				}
				eff[cx][id] = d
			}
		}
		for _, id := range p.ids {
			run, prev, prevCX := 0.0, 0.0, ""
			for _, cx := range gateRoute(p.in.Directions[id]) {
				base, ok := p.base[cx][id]
				if !ok {
					continue
				}
				if p.seen[cx][id] {
					run, prev, prevCX = 0, base, cx
					continue
				}
				var floor float64
				if prevCX != "" {
					floor = prev + gateTravel(prevCX, cx)
				}
				if p.locked[cx][id] {
					// Locked trains move only by progression: the travel floor, the
					// observed-trigger floor, and a delay carried from upstream.
					need, has := 0.0, false
					raise := func(x float64) {
						if !has || x > need {
							need, has = x, true
						}
					}
					if run > 0 {
						raise(run)
					}
					if f, ok := p.triggerFloor(cx, id); ok {
						push := f - base
						raise(push)
						run = math.Max(run, push) // a train passing later stays late downstream
					}
					if d := headway[cx][id]; d > 0 { // spacing behind the train ahead, carried downstream
						raise(d)
						run = math.Max(run, d)
					}
					if prevCX != "" {
						raise(floor - base)
					}
					if has && need > next[cx][id]+gateGrowthEps {
						next[cx][id] = need
					}
					prev, prevCX = base+next[cx][id], cx
					continue
				}
				need := run
				if prevCX != "" {
					need = math.Max(need, floor-base)
				}
				if need > next[cx][id]+gateGrowthEps {
					next[cx][id] = need
				}
				hold := 0.0
				if t, ok := held[cx][id]; ok {
					hold = t - base
				}
				run = math.Max(math.Max(run, hold), headway[cx][id])
				prev, prevCX = base+math.Max(eff[cx][id], next[cx][id]), cx
			}
		}
		ok := true
		for _, cx := range CrossingOrder {
			for _, dn := range []string{"N", "S"} {
				var ids []string
				for _, id := range p.ids {
					if _, known := p.base[cx][id]; known && p.in.Directions[id] == dn {
						ids = append(ids, id)
					}
				}
				sort.SliceStable(ids, func(i, j int) bool { return p.base[cx][ids[i]] < p.base[cx][ids[j]] })
				rank := p.in.queueRank
				if allowHold && rank.first != "" {
					for i := 1; i < len(ids); i++ {
						a, b := ids[i-1], ids[i]
						if a == rank.opposite && b == rank.first && !p.locked[cx][a] && !p.locked[cx][b] && math.Abs(p.base[cx][a]-p.base[cx][b]) <= 60 {
							ids[i-1], ids[i] = b, a
							break
						}
					}
				}
				for i := 1; i < len(ids); i++ {
					t0, t1 := ids[i-1], ids[i]
					b0, b1 := p.base[cx][t0], p.base[cx][t1]
					e0 := b0 + math.Max(eff[cx][t0], next[cx][t0])
					need := e0 + math.Min(gateMinHeadway, math.Abs(b1-b0)) - b1
					if need > math.Max(eff[cx][t1], next[cx][t1])+gateSettleEps {
						if p.locked[cx][t1] && !p.spacingMovable(cx, t1) {
							ok = false
						} else {
							next[cx][t1] = need
							headway[cx][t1] = math.Max(headway[cx][t1], need)
						}
					}
				}
			}
		}
		if !ok {
			return nil, nil, false
		}
		stable := true
		for _, cx := range CrossingOrder {
			for id, a := range next[cx] {
				if math.Abs(a-late[cx][id]) >= gateSettleEps {
					stable = false
					break
				}
			}
			if !stable {
				break
			}
		}
		if stable {
			published := newGateTimes()
			for _, cx := range CrossingOrder {
				for id, d := range eff[cx] {
					if math.Abs(d) > gateSettleEps {
						published[cx][id] = p.base[cx][id] + d
					}
				}
			}
			return out, published, true
		}
		late = next
	}
	return nil, nil, false
}

// GateForecast returns the gate cycles and any revised passage clocks. If
// a queue fit cannot settle without changing an observed event, it retries
// without holds and finally retains the unresolved raw spans.
func GateForecast(in GateInput) (map[string][]GateWindow, map[string]map[string]float64) {
	w, h, _ := gateForecast(in)
	return w, h
}

// gateForecast also returns the narrow-join decisions of the returned fit, for the next refresh.
func gateForecast(in GateInput) (map[string][]GateWindow, map[string]map[string]float64, map[string]map[gateJoinPair]narrowDecision) {
	p := prepareGate(in)
	for _, allowHold := range []bool{true, false} {
		if w, h, ok := p.settle(allowHold); ok {
			return w, h, p.narrowStock
		}
	}
	w := make(map[string][]GateWindow, len(CrossingOrder))
	for _, cx := range CrossingOrder {
		w[cx], _ = p.crossing(cx, nil, false)
		for i := range w[cx] {
			if w[cx][i].Unsupported {
				w[cx][i].Reason = gateReasonQueueUnsettled
			}
		}
	}
	return w, newGateTimes(), p.narrowStock
}

// spacingMovable reports whether a locked train's passage at cx may move later to keep
// gateMinHeadway behind the train ahead. Its observed trigger fixes the closing
// independently of the passage, so only an observed passage at or after cx (a fixed
// point on its way) rules the move out.
func (p preparedGate) spacingMovable(cx, id string) bool {
	after := false
	for _, c := range gateRoute(p.in.Directions[id]) {
		if c == cx {
			after = true
		}
		if after && p.seen[c][id] {
			return false
		}
	}
	return after
}
