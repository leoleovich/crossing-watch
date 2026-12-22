package trajectory

import (
	"cmp"
	"crossingwatch/internal/corridor"
	"math"
	"slices"
	"sort"
	"strings"
	"time"
)

var stationDistances = corridor.Stations()
var crossingDistances = corridor.CrossingDistances()

const (
	analogDaySeconds  = 86400
	analogTODMax      = 3600
	unknownAnalogTime = 9e18
)

// Trip is the complete trajectory used to form one historical or same-day
// analog. Known is nil for history; otherwise its entries are first-visible
// timestamps for the corresponding events.
type Trip struct {
	ID, Direction, Kind, Signature string
	Seq                            []string
	Ev, Known                      map[Key]float64
	Passage, PassageKnown          map[string]float64
}

func analogTrainCode(id string) string {
	code, _, _ := strings.Cut(id, "|")
	return code
}

func analogTOD(t float64) float64 {
	r := math.Mod(t, analogDaySeconds)
	if r < 0 {
		r += analogDaySeconds
	}
	return r
}

func analogCorridor(seq []string) []string {
	c := make([]string, 0, len(seq))
	for _, s := range seq {
		if _, ok := stationDistances[s]; ok {
			c = append(c, s)
		}
	}
	return c
}

func analogRouteKey(kind string, cor []string) string {
	if kind == "DART" {
		return "DART"
	}
	return "X:" + strings.Join(cor, ",")
}

func analogFirstNonzero(a, b float64) float64 {
	if a != 0 {
		return a
	}
	return b
}

func NewTrip(id, dir, kind string, seq []string, ev, known map[Key]float64) *Trip {
	cor := analogCorridor(seq)
	tr := &Trip{
		ID: id, Direction: dir, Kind: kind, Signature: analogRouteKey(kind, cor),
		Seq: seq, Ev: ev, Known: known,
		Passage: make(map[string]float64), PassageKnown: make(map[string]float64),
	}
	for crossing, km := range crossingDistances {
		a, b, ok := corridor.Bracket(dir, km, cor)
		if !ok {
			continue
		}
		da := analogFirstNonzero(ev[Key{a, "D"}], ev[Key{a, "A"}])
		ab := analogFirstNonzero(ev[Key{b, "A"}], ev[Key{b, "D"}])
		if da != 0 && ab != 0 && ab-da >= 0 && ab-da <= 900 {
			tr.Passage[crossing] = da + (ab-da)*(km-stationDistances[a])/(stationDistances[b]-stationDistances[a])
			if known != nil {
				ka := analogFirstNonzero(known[Key{a, "D"}], known[Key{a, "A"}])
				kb := analogFirstNonzero(known[Key{b, "A"}], known[Key{b, "D"}])
				tr.PassageKnown[crossing] = math.Max(analogFirstNonzero(ka, unknownAnalogTime), analogFirstNonzero(kb, unknownAnalogTime))
			}
		}
	}
	return tr
}

type analogIndexKey struct {
	dir string
	key Key
}

type analogIndexRow struct {
	tod  float64
	trip *Trip
}

// AnalogIndex ranks a prior trip by time of day and train ID, so exact
// timestamp ties don't depend on Go map iteration order.
type AnalogIndex map[analogIndexKey][]analogIndexRow

func newAnalogIndex(trips []*Trip) AnalogIndex {
	out := make(AnalogIndex)
	for _, tr := range trips {
		for k, t := range tr.Ev {
			x := analogIndexKey{tr.Direction, k}
			out[x] = append(out[x], analogIndexRow{analogTOD(t), tr})
		}
	}
	for _, rows := range out {
		slices.SortStableFunc(rows, func(a, b analogIndexRow) int {
			if n := cmp.Compare(a.tod, b.tod); n != 0 {
				return n
			}
			return cmp.Compare(a.trip.ID, b.trip.ID)
		})
	}
	return out
}

func (a AnalogIndex) near(dir string, k Key, t float64) []analogIndexRow {
	v := a[analogIndexKey{dir, k}]
	x := analogTOD(t)
	lo := sort.Search(len(v), func(i int) bool { return v[i].tod >= x-analogTODMax })
	hi := sort.Search(len(v), func(i int) bool { return v[i].tod > x+analogTODMax })
	return v[lo:hi]
}

type weightedAnalogValue struct{ value, weight float64 }

// Sort weights as well as values, matching sorted((value, weight)) in the
// original. Order can matter for a quantile sitting exactly at a tie.
func sortAnalogValues(p []weightedAnalogValue) {
	slices.SortFunc(p, func(a, b weightedAnalogValue) int {
		if n := cmp.Compare(a.value, b.value); n != 0 {
			return n
		}
		return cmp.Compare(a.weight, b.weight)
	})
}

// The production replay used Python 3.12's compensated sum for weights,
// but a plain cumulative loop when walking the sorted quantile.
type analogSum struct{ hi, lo float64 }

func (s *analogSum) add(x float64) {
	t := s.hi + x
	if math.Abs(s.hi) >= math.Abs(x) {
		s.lo += (s.hi - t) + x
	} else {
		s.lo += (x - t) + s.hi
	}
	s.hi = t
}

func (s analogSum) value() float64 { return s.hi + s.lo }

func analogValueWeight(p []weightedAnalogValue) float64 {
	var s analogSum
	for _, a := range p {
		s.add(a.weight)
	}
	return s.value()
}

func analogQuantSorted(p []weightedAnalogValue, q, total float64) float64 {
	if len(p) == 0 {
		return 0
	}
	acc := 0.0
	for _, a := range p {
		acc += a.weight
		if acc >= total*q {
			return a.value
		}
	}
	return p[len(p)-1].value
}

type Forecaster struct {
	H AnalogIndex
	// Params intentionally mirrors the small frozen Python parameter set.
	P map[string]float64
}

func NewForecaster(trips []*Trip) *Forecaster {
	return &Forecaster{H: newAnalogIndex(trips), P: map[string]float64{
		"tod_scale": 1500, "same_w": 3, "same_half": 3600, "grace": 45,
		"floor": 30, "min_w": 3, "headway": 75, "move_lag": 60, "hard_eps": 0.02,
		"same_code_w": 3, "pi_A": 0.01, "eta_A": 0.074, "tau_A": 130,
		"pi_D": 0.02, "eta_D": 0.09, "tau_D": 51,
	}}
}

type analogCandidate struct {
	trip         *Trip
	weight       float64
	availability *float64
}

type analogHypothesis struct {
	analogCandidate
	shift float64
}

func (c analogCandidate) knownAt(known map[Key]float64, k Key) bool {
	if c.availability == nil {
		return true
	}
	v, ok := known[k]
	return ok && v <= *c.availability
}

// PredictTrain borrows time deltas from similar trips. It preserves the
// production weighting of normal, frozen-feed and held-in-place hypotheses,
// then applies the frozen departure-time floor to the forecast medians.
func (f *Forecaster) PredictTrain(tid string, av float64, anchor Anchor, seq []string, dir, kind string, sched map[string][2]float64, targets []Key, soft *float64, hard []Constraint, same []*Trip) map[Key]Estimate {
	return f.predictTrain(tid, av, anchor, seq, dir, kind, sched, targets, soft, hard, same, Key{}, "")
}

// PredictWithDepartureFloor constrains the crossing immediately ahead.
// They do not impose an extra dwell on a later crossing that is already supported.
func (f *Forecaster) PredictWithDepartureFloor(k Key, crossing string, tid string, av float64, anchor Anchor, seq []string, dir, kind string, sched map[string][2]float64, targets []Key, soft *float64, hard []Constraint, same []*Trip) map[Key]Estimate {
	if k == (Key{}) || crossing == "" {
		return f.PredictTrain(tid, av, anchor, seq, dir, kind, sched, targets, soft, hard, same)
	}
	station, at := -1, -1
	for i, code := range seq {
		if code == k.Code && station < 0 {
			station = i
		}
		if code == anchor.Code && at < 0 {
			at = i
		}
	}
	// A real departure (or a later observation on this route) supersedes a
	// timetable floor, especially if the train really left early.
	if sched[k.Code][1] == 0 || station < 0 || at > station || at == station && anchor.Event == "D" {
		return f.PredictTrain(tid, av, anchor, seq, dir, kind, sched, targets, soft, hard, same)
	}
	withMarker := append(append([]Key(nil), targets...), k)
	return f.predictTrain(tid, av, anchor, seq, dir, kind, sched, withMarker, soft, hard, same, k, crossing)
}

func (f *Forecaster) predictTrain(tid string, av float64, anchor Anchor, seq []string, dir, kind string, sched map[string][2]float64, targets []Key, soft *float64, hard []Constraint, same []*Trip, localDeparture Key, localCrossing string) map[Key]Estimate {
	out := make(map[Key]Estimate)
	k0, tX := Key{anchor.Code, anchor.Event}, anchor.Time
	p := f.P
	cor := analogCorridor(seq)
	sig := analogRouteKey(kind, cor)
	order := make([]Key, 0, 2*len(seq))
	head := -1
	for _, c := range seq {
		for _, ev := range []string{"A", "D"} {
			k := Key{c, ev}
			if k == k0 && head < 0 {
				head = len(order)
			}
			order = append(order, k)
		}
	}
	if head < 0 {
		return out
	}
	later := order[head+1:]
	clock := av
	if soft != nil {
		clock = *soft
	}
	elapsed := clock - tX
	cands := make([]analogCandidate, 0)
	code := analogTrainCode(tid)
	for _, a := range f.H.near(dir, k0, tX) {
		tr := a.trip
		if tr.Signature != sig || tr.ID == tid {
			continue
		}
		diff := (a.tod - analogTOD(tX)) / p["tod_scale"]
		w := math.Exp(-(diff * diff))
		w *= historicalDayTypeWeight(tX, tr.Ev[k0])
		if p["same_code_w"] != 1 && analogTrainCode(tr.ID) == code {
			w *= p["same_code_w"]
		}
		cands = append(cands, analogCandidate{tr, w, nil})
	}
	for _, tr := range same {
		if tr.Signature != sig || tr.ID == tid {
			continue
		}
		dt := math.Abs(tr.Ev[k0] - tX)
		w := p["same_w"] * math.Pow(0.5, dt/p["same_half"])
		cands = append(cands, analogCandidate{tr, w, &av})
	}
	if len(cands) == 0 {
		return out
	}
	cons := make([]Constraint, 0, len(hard))
	for _, c := range hard {
		for _, k := range later {
			if c.Key == k {
				cons = append(cons, c)
				break
			}
		}
	}
	pi, eta, tau := p["pi_"+k0.Event], p["eta_"+k0.Event], p["tau_"+k0.Event]
	var tot, survival analogSum
	surv := make([]analogCandidate, 0, len(cands))
	all := make([]analogCandidate, 0, len(cands))
	nx := make([]weightedAnalogValue, 0, len(cands))
	for _, c := range cands {
		tot.add(c.weight)
		tr := c.trip
		x0 := tr.Ev[k0]
		next, nextOK := 0.0, false
		for _, k := range later {
			v, ok := tr.Ev[k]
			if ok && c.knownAt(tr.Known, k) {
				next, nextOK = v-x0, true
				nx = append(nx, weightedAnalogValue{next, c.weight})
				break
			}
		}
		hw := 1.0
		for _, d := range cons {
			if v, ok := tr.Ev[d.Key]; ok {
				tt := tX + (v - x0)
				if (d.Lo != nil && tt < *d.Lo) || (d.Hi != nil && tt > *d.Hi) {
					hw *= p["hard_eps"]
				}
			}
		}
		c.weight *= hw
		all = append(all, c)
		if !nextOK || next >= elapsed-p["grace"] {
			surv = append(surv, c)
			survival.add(c.weight)
		}
	}
	med := 0.0
	if len(nx) > 0 {
		sortAnalogValues(nx)
		med = analogQuantSorted(nx, .5, analogValueWeight(nx))
	}
	over := math.Max(0, elapsed-med)
	wM, wF, wH := (1-pi-eta)*(survival.value()/tot.value()), pi, eta*math.Exp(-over/tau)
	z := wM + wF + wH
	pool := make([]analogHypothesis, 0, len(surv)+2*len(all))
	for _, c := range surv {
		c.weight = c.weight * wM / z
		pool = append(pool, analogHypothesis{c, 0})
	}
	for _, c := range all {
		c.weight = c.weight * wF / z
		pool = append(pool, analogHypothesis{c, 0})
	}
	hshift := math.Max(0, elapsed-p["grace"])
	for _, c := range all {
		c.weight = c.weight * wH / z
		pool = append(pool, analogHypothesis{c, hshift})
	}
	vals := make([]weightedAnalogValue, 0, len(pool))
	for _, tg := range targets {
		if tg.Code == "cx" {
			if _, _, ok := corridor.Bracket(dir, crossingDistances[tg.Event], cor); !ok {
				continue
			}
		}
		vals = vals[:0]
		for _, c := range pool {
			tr := c.trip
			var v float64
			var ok bool
			if tg.Code == "cx" {
				v, ok = tr.Passage[tg.Event]
				if c.availability != nil {
					kav, kok := tr.PassageKnown[tg.Event]
					ok = ok && kok && kav <= *c.availability
				}
			} else {
				v, ok = tr.Ev[tg]
				ok = ok && c.knownAt(tr.Known, tg)
			}
			if !ok {
				continue
			}
			off := v - tr.Ev[k0]
			if off < 0 {
				continue
			}
			vals = append(vals, weightedAnalogValue{tX + off + c.shift, c.weight})
		}
		if len(vals) == 0 || analogValueWeight(vals) < 1e-6 {
			continue
		}
		sortAnalogValues(vals)
		tw := analogValueWeight(vals)
		out[tg] = Estimate{analogQuantSorted(vals, .5, tw), analogQuantSorted(vals, .1, tw), analogQuantSorted(vals, .9, tw), float64(len(vals))}
	}
	shift := 0.0
	cum := make(map[Key]float64, len(order))
	for _, k := range order {
		v, ok := out[k]
		if ok {
			v[0] += shift
			if k.Event == "D" && k != localDeparture && sched[k.Code][1] != 0 {
				floor := sched[k.Code][1] - p["floor"]
				if v[0] < floor {
					shift += floor - v[0]
					v[0] = floor
				}
			}
			out[k] = v
		}
		cum[k] = shift
	}
	if shift != 0 {
		for crossing, km := range crossingDistances {
			k := Key{"cx", crossing}
			v, ok := out[k]
			if !ok {
				continue
			}
			if a, _, ok := corridor.Bracket(dir, km, cor); ok {
				v[0] += cum[Key{a, "D"}]
				out[k] = v
			}
		}
	}
	if localCrossing != "" {
		k := Key{"cx", localCrossing}
		departure, hasDeparture := out[localDeparture]
		passage, hasPassage := out[k]
		delete(out, localDeparture)
		delta := sched[localDeparture.Code][1] - p["floor"] - departure[0]
		if hasDeparture && hasPassage && delta > 0 {
			route := corridor.TravelOrder(dir)
			for i, c := range route {
				if c != localCrossing || i+1 == len(route) {
					continue
				}
				for _, next := range route[i+1:] {
					if q, exists := out[Key{"cx", next}]; exists {
						// Respect the first supported crossing already ahead,
						// including when an intermediate crossing is missing.
						delta = math.Min(delta, q[0]-passage[0]-corridor.MinimumTravelSeconds(c, next))
						break
					}
				}
			}
			if delta > 0 {
				passage[0] += delta
				out[k] = passage
			}
		}
	}
	return out
}

// Weekday history remains a fallback on weekends: the public reference
// archive may contain only a few weekend service days. Do not remove usable
// trajectories or reduce support for sparse routes.
const weekendWeekdayWeight = .85

func historicalDayTypeWeight(target, historical float64) float64 {
	weekend := func(t float64) bool {
		day := time.Unix(int64(t), 0).UTC().Weekday()
		return day == time.Saturday || day == time.Sunday
	}
	if weekend(target) && !weekend(historical) {
		return weekendWeekdayWeight
	}
	return 1
}
