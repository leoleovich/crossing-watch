package main

import (
	"math"
	"sort"
	"strings"
)

// Repair missing published dwell only at a verified current stop. A received
// departure timestamp or coherent positive dwell remains authoritative.
// If the repaired departure invalidates a later arrival, recompute the
// affected leg without changing the public closure grouping rules.
const (
	chainMinSamples  = 5  // recent recorded dwells needed before a learned dwell is used
	unseenEventFloor = 45 // s: an event not yet visible probably happened no earlier than this
	holdAllowance    = 65 // s: allow for a late report before calling the dwell unresolved
)

func stopKind(x *TrackedTrain, code string) string {
	if s, ok := x.Stops[code]; ok && strings.TrimSpace(s.Kind) != "" {
		return strings.ToUpper(strings.TrimSpace(s.Kind))
	}
	return "S"
}

// Timing points (non-stopping passes) are learned separately from stops.
func dwellKey(dir, code, kind string) string {
	if kind == "T" {
		return dir + "/" + code + "/T"
	}
	return dir + "/" + code
}

// learnedDwell returns the median and 90th percentile of recent recorded
// dwells for this station, direction and stop kind.
func (t *Tracker) learnedDwell(dir, code, kind string) (median, p90 int64, ok bool) {
	s := t.Dwells[dwellKey(dir, code, kind)]
	if s == nil || len(s.Values) < chainMinSamples {
		return 0, 0, false
	}
	v := append([]int64(nil), s.Values...)
	sort.Slice(v, func(i, j int) bool { return v[i] < v[j] })
	return v[len(v)/2], v[len(v)*9/10], true
}

func (t *Tracker) learnedRunBetween(from, to string) int64 {
	return t.Runs[from+"/"+to].learnedRun(math.Abs(stations[to] - stations[from]))
}

// normalDwellInProgress reports whether an arrived, not yet departed train is
// still within a normal recorded dwell plus reporting lag. Origins and
// destinations are excluded: their layovers are not station dwells.
func (t *Tracker) normalDwellInProgress(x *TrackedTrain, code string, arrival, now int64) bool {
	kind := stopKind(x, code)
	if arrival <= 0 || kind == "O" || kind == "D" || kind == "DESTINATION" {
		return false
	}
	if s, ok := x.Stops[code]; !ok || s.Departure > 0 || (s.ExpectedA > 0 && s.ExpectedD > s.ExpectedA) {
		return false
	}
	if b, ok := x.Board[code]; ok && now-x.BoardSeen[code] <= boardFresh && b.A > 0 && b.D > b.A {
		return false
	}
	_, p90, ok := t.learnedDwell(x.Direction, code, kind)
	return ok && now >= arrival && now-arrival <= p90+holdAllowance
}

// estimateDeparture sets an unconfirmed departure from the learned dwell, or
// keeps the previous published-dwell behaviour without enough samples.
// a0/d0 are the stop's arrival/departure before chaining.
func (t *Tracker) estimateDeparture(p *Plan, i int, a0, d0, now int64) {
	f := &p.Stops[i]
	if f.ActualD {
		return
	}
	kind := stopKind(p.X, f.Code)
	med, _, ok := t.learnedDwell(p.X.Direction, f.Code, kind)
	switch {
	case kind == "D" || kind == "DESTINATION" || kind == "O":
		f.D = max(f.D, f.A) // origin layovers and terminations are not station dwells
	case ok && !f.ActualD && (f.BaseD <= f.BaseA || f.BaseD <= f.A):
		// Repair missing/contradictory dwell, don't replace coherent available expectations.
		f.D = max(f.A+med, now-unseenEventFloor)
	case f.A < a0:
		f.D = f.A + max(0, d0-a0) // arrival moved earlier: keep the plan's own dwell
	case (f.ActualA && i != p.anchor) || f.A > a0:
		if f.BaseA > 0 && f.BaseD >= f.BaseA {
			f.D = max(f.D, f.A+f.BaseD-f.BaseA)
		}
	}
}

// chainAnchor (pass 1) resolves the departure at each train's latest stop, so
// pass 2 can read every leader's current-station departure independently of
// processing order.
func (t *Tracker) chainAnchor(p *Plan, now int64) {
	if p.Unresolved || p.anchor < 0 || len(p.Stops) == 0 {
		return
	}
	i := p.anchor
	a, d := p.Stops[i].A, p.Stops[i].D
	if !p.Stops[i].ActualA || !t.normalDwellInProgress(p.X, p.Stops[i].Code, a, now) {
		return
	}
	t.estimateDeparture(p, i, a, d, now)
	if p.Stops[i].D != d {
		p.Chained = true
	}
}

// chainForward (pass 2) re-anchors each later stop on the learned recorded run
// from the previous stop, unless a same-direction leader still occupies that
// leg (blockedSegment), and floors not-yet-visible events at now-45 s.
func (t *Tracker) chainForward(p *Plan, plans []*Plan, now int64) {
	if p.Unresolved || p.anchor < 0 || !p.Chained {
		return
	}
	for i := p.anchor + 1; i < len(p.Stops); i++ {
		f := &p.Stops[i]
		a, d := f.A, f.D
		if !f.ActualA {
			prev := p.Stops[i-1]
			run := t.learnedRunBetween(prev.Code, f.Code)
			if run > 0 && blockedSegment(plans, p, prev, *f, prev.D+run) {
				run = 0 // a leader is still on this leg: keep the published estimate
			}
			if run > 0 && f.A <= prev.D {
				f.A = max(prev.D+run, now-unseenEventFloor)
			} else if f.A <= prev.D && (prev.ActualD || (prev.BaseD > 0 && prev.D > prev.BaseD)) {
				// Previous behaviour: trust a fresh published arrival unless it
				// contradicts the confirmed or delayed previous departure.
				fallback := int64(0)
				if prev.BaseD > 0 && f.BaseA >= prev.BaseD {
					fallback = f.BaseA - prev.BaseD
				}
				if fallback == 0 {
					fallback = t.Runs[prev.Code+"/"+f.Code].median()
				}
				f.A = max(f.A, prev.D+fallback)
			}
		}
		// A learned dwell only repairs the opening anchor; subsequent stops
		// retain their own published duration if the repair moves arrival.
		if !f.ActualD && f.A > a {
			f.D = max(f.D, f.A+max(0, d-a))
		}
		if f.A == a && f.D == d {
			break
		}
	}
}
