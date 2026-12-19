package native

import (
	"math"
	"sort"
	"strings"
)

const (
	gateMinOpen            = 20.0
	gateMinLead            = 60.0
	gateMaxLead            = 420.0
	gateMinHeadway         = 120.0
	gateMaxSpeed           = 25.0
	gateMaxPasses          = 8
	gateLongSouthLansdowne = 45.0
	gateGrowthEps          = 1e-9
	gateSettleEps          = 1e-6
)

type gateParams struct {
	lead, release, gap, maxHold, reopen, recloseLead float64
	triggerN, triggerS                               float64
}

type gateOpeningDefaults struct {
	lead, release, triggerN, triggerS float64
}

var gateDefaultsByCrossing = map[string]gateOpeningDefaults{
	"lansdowne":  {lead: 143.1, release: 22.8, triggerS: 5.5},
	"serpentine": {lead: 142.6, release: 20.1, triggerN: 25.0, triggerS: 18.2},
}

func crossingGateParams(cx string, over map[string]map[string]float64) gateParams {
	p := gateParams{lead: 145, release: 25, gap: -5, maxHold: 230, reopen: 30, recloseLead: 50}
	if defaults, ok := gateDefaultsByCrossing[cx]; ok {
		p.lead, p.release, p.triggerN, p.triggerS = defaults.lead, defaults.release, defaults.triggerN, defaults.triggerS
	}
	o, ok := over[cx]
	if !ok {
		o = over["*"]
	}
	for k, v := range o {
		switch k {
		case "lead":
			p.lead = v
		case "release":
			p.release = v
		case "gap":
			p.gap = v
		case "tmax":
			p.maxHold = v
		case "reopen":
			p.reopen = v
		case "reclose_lead":
			p.recloseLead = v
		case "trig_N":
			p.triggerN = v
		case "trig_S":
			p.triggerS = v
		}
	}
	return p
}

type GateWindow struct {
	Start, End  float64
	IDs         []string
	Unsupported bool
}

type gateCandidate struct {
	id                           string
	amber, clear, passage, sigma float64
	direction                    string
	observedTriggerAmber         bool
}

func fitGateCycles(inputs []gateCandidate, p gateParams, theta float64, locked map[string]bool, allowHold bool) ([]GateWindow, map[string]float64) {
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
	for len(rem) > 0 {
		a := rem[0]
		rem = rem[1:]
		orig, conflict := a, -1
		if len(out) > 0 {
			prev := &out[len(out)-1]
			if a.amber < prev.End+gateMinOpen {
				if locked[a.id] || !allowHold {
					out = unavailableWith(out, a, p.release)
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
				if pJoin >= theta || observedOverlap {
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
			out = unavailableWith(out, b, p.release)
			delete(held, a.id)
			rem = append([]gateCandidate{orig}, rem...)
			continue
		}
		out = append(out, w)
	}
	return out, held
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

func validGateDirection(d string) bool { return d == "N" || d == "S" }

var gateNorthOrder = []string{"merrion", "sydney", "sandymount", "serpentine", "lansdowne"}

func gateRoute(direction string) []string {
	switch direction {
	case "N":
		return gateNorthOrder
	case "S":
		return CrossingOrder
	}
	return nil
}

// GateInput is the as-of input to the gate solver. All clocks are in
// the same seconds scale and stamps contain only events known at Issue.
type GateInput struct {
	Issue          float64
	Directions     map[string]string
	Forecasts      map[string]map[Key]Estimate
	Stamps         map[string]map[Key]float64
	PredictArrival func(tid string) (float64, bool)
	CarryCrossings map[string]map[string]bool // optional restriction for carried train IDs
	Over           map[string]map[string]float64
	Theta          float64
}

func VisiblePassage(direction, crossing string, stamps map[Key]float64) (float64, bool) {
	crossKM, ok := CX[crossing]
	if !ok || !validGateDirection(direction) {
		return 0, false
	}
	var codes []string
	for k := range stamps {
		codes = append(codes, k.Code)
	}
	a, b, ok := bracket(direction, crossKM, codes)
	if !ok {
		return 0, false
	}
	da, ab := stamps[Key{a, "D"}], stamps[Key{b, "A"}]
	f := (crossKM - ST[a]) / (ST[b] - ST[a])
	if da != 0 && ab != 0 && ab-da >= 0 && ab-da <= 900 {
		return da + (ab-da)*f, true
	}
	if ab != 0 {
		return ab - (1-f)*90, true
	}
	if bd := stamps[Key{b, "D"}]; bd != 0 {
		return (bd - 30) - (1-f)*90, true
	}
	return 0, false
}

var gateMarkersByCrossingDirection = map[closingKey]Key{
	{"lansdowne", "S"}:  {"GCDK", "A"},
	{"serpentine", "S"}: {"GCDK", "D"},
	{"serpentine", "N"}: {"SIDNY", "D"},
}

func gateTrigger(cx, dn string) (Key, bool) {
	key, ok := gateMarkersByCrossingDirection[closingKey{cx, dn}]
	return key, ok
}

func gateTravel(a, b string) float64 { return math.Abs(CX[a]-CX[b]) * 1000 / gateMaxSpeed }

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
	observed, seen, locked                                                        gateSets
	params                                                                        map[string]gateParams
	sigma, knownTrigger, estimatedTrigger, knownRearArrival, estimatedRearArrival gateTimes
}

func prepareGate(in GateInput) preparedGate {
	p := preparedGate{in: in, ids: orderedKeys(in.Directions), base: newGateTimes(), observed: newGateSets(),
		seen: newGateSets(), locked: newGateSets(), params: make(map[string]gateParams, len(CrossingOrder)),
		sigma: newGateTimes(), knownTrigger: newGateTimes(), estimatedTrigger: newGateTimes(),
		knownRearArrival: newGateTimes(), estimatedRearArrival: newGateTimes()}
	for _, cx := range CrossingOrder {
		p.params[cx] = crossingGateParams(cx, in.Over)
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
				q, ok := fc[Key{"cx", cx}]
				if !ok {
					continue
				}
				t = q[0]
				sigma = math.Max(5, (q[2]-q[1])/2.56)
			}
			if t < in.Issue-900 || t > in.Issue+3600 {
				continue
			}
			p.base[cx][id] = t
			p.sigma[cx][id] = sigma
			if cx == "lansdowne" && dn == "S" && !strings.HasPrefix(id, "E") {
				if at, ok := st[Key{"LDWNE", "A"}]; ok {
					if at != 0 {
						p.knownRearArrival[cx][id] = at
					}
				} else if in.PredictArrival != nil {
					if at, ok := in.PredictArrival(id); ok && at != 0 {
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
		if a, ok := p.knownRearArrival[cx][id]; ok {
			clear = math.Max(t, a+gateLongSouthLansdowne)
		} else if a, ok := p.estimatedRearArrival[cx][id]; ok {
			clear = math.Max(t, a+delay+gateLongSouthLansdowne)
		}
		rows = append(rows, gateCandidate{id: id, amber: amber, clear: clear, passage: t, sigma: p.sigma[cx][id], direction: dn, observedTriggerAmber: observedTriggerAmber})
	}
	return fitGateCycles(rows, s, p.in.Theta, p.locked[cx], allowHold)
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
				for i := 1; i < len(ids); i++ {
					t0, t1 := ids[i-1], ids[i]
					b0, b1 := p.base[cx][t0], p.base[cx][t1]
					e0 := b0 + math.Max(eff[cx][t0], next[cx][t0])
					need := e0 + math.Min(gateMinHeadway, b1-b0) - b1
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
	p := prepareGate(in)
	for _, allowHold := range []bool{true, false} {
		if w, h, ok := p.settle(allowHold); ok {
			return w, h
		}
	}
	w := make(map[string][]GateWindow, len(CrossingOrder))
	for _, cx := range CrossingOrder {
		w[cx], _ = p.crossing(cx, nil, false)
	}
	return w, newGateTimes()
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
