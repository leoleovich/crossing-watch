package app

import (
	"math"
	"sort"
)

// A stop timeline merges public expectations with confirmed events. It does not
// extrapolate a train beyond an overdue departure or invent a running speed.
type ForecastStop struct {
	Code                   string
	A, D                   int64
	ActualA, ActualD       bool
	BaseA, BaseD           int64
	PublishedA, PublishedD bool // live expectation, not scheduled or copied fallback
}
type Plan struct {
	X                 *TrackedTrain
	Stops             []ForecastStop
	Adjusted          bool
	Unresolved        bool
	InferredDeparture bool
	ReportedDeparture string
	QueuedOnPath      bool
	QueueBlockedAt    string
	Uncertainty       int64
	OrderKnown        bool
	Chained           bool // stops re-anchored on learned recorded run/dwell (chain.go)
	anchor            int  // index of the latest confirmed stop, -1 if none
}

func (t *Tracker) plan(x *TrackedTrain, now int64) *Plan {
	p := &Plan{X: x, Uncertainty: 60, OrderKnown: x.PositionKnown && now-x.LastEvent <= retention, anchor: -1}
	if reported, ok := reportedBoardStation(x, now); ok && x.PositionKnown && stations[reported] != x.Position {
		p.OrderKnown = false
	}
	if x.Direction == "" {
		return p
	}
	all := map[string]ForecastStop{}
	for k, r := range x.Board {
		if now-x.BoardSeen[k] > boardFresh {
			continue
		}
		all[k] = ForecastStop{Code: k, A: r.A, D: r.D, BaseA: r.A, BaseD: r.D, PublishedA: !r.FallbackA, PublishedD: !r.FallbackD}
	}
	for k, s := range x.Stops {
		f := all[k]
		f.Code = k
		if s.ExpectedA > 0 && now-s.Updated <= detailFresh && f.A == 0 {
			f.A = s.ExpectedA
			f.PublishedA = true
		}
		if s.ExpectedD > 0 && now-s.Updated <= detailFresh && f.D == 0 {
			f.D = s.ExpectedD
			f.PublishedD = true
		}
		if f.A == 0 {
			f.A = s.ScheduledA
		}
		if f.D == 0 {
			f.D = s.ScheduledD
		}
		f.BaseA = f.A
		f.BaseD = f.D
		if s.Arrival > 0 {
			f.A = s.Arrival
			f.ActualA = true
		}
		if s.Departure > 0 {
			f.D = s.Departure
			f.ActualD = true
		}
		all[k] = f
	}
	for _, f := range all {
		if f.A == 0 {
			f.A = f.D
		}
		if f.D == 0 {
			f.D = f.A
		}
		if f.A > 0 && f.D > 0 {
			p.Stops = append(p.Stops, f)
		}
	}
	sort.Slice(p.Stops, func(i, j int) bool {
		if x.Direction == "N" {
			return stations[p.Stops[i].Code] > stations[p.Stops[j].Code]
		}
		return stations[p.Stops[i].Code] < stations[p.Stops[j].Code]
	})
	last, known := x.latest()
	lastIndex := -1
	for i, s := range p.Stops {
		if known && s.Code == last.Code {
			lastIndex = i
		}
	}
	p.anchor = lastIndex
	// An observed arrival without a departure establishes that a train may
	// still be held, not when it will leave. Do not shift its ETA forward with
	// the poll clock. Only a fresh future departure or a coherent next-stop
	// arrival plus independent runtime evidence can support a new estimate.
	if lastIndex >= 0 && last.Arrival > 0 && last.Departure == 0 &&
		last.Kind != "D" && last.Kind != "DESTINATION" {
		f := &p.Stops[lastIndex]
		// A published departure in the past is not evidence of a hold: the
		// published dwell is often 0 s and departures appear ~65 s late. Only
		// a dwell beyond the learned p90 plus reporting lag is treated as held.
		if !(f.PublishedD && f.BaseD >= f.A && f.BaseD >= now) && !t.normalDwellInProgress(x, f.Code, last.Arrival, now) {
			p.Uncertainty = 150
			p.Unresolved = true
			if lastIndex+1 < len(p.Stops) {
				next := p.Stops[lastIndex+1]
				km := math.Abs(stations[next.Code] - stations[f.Code])
				run := t.Runs[f.Code+"/"+next.Code].learnedRun(km)
				if run == 0 {
					depart, arrive := last.ScheduledD, x.Stops[next.Code].ScheduledA
					d := arrive - depart
					if depart > 0 && plausibleRun(d, km) {
						run = d
					}
				}
				if !next.ActualA && next.PublishedA && run > 0 {
					depart := next.BaseA - run
					report := latestBoardProgress(x, now)
					// Matching station boards can say the train left before
					// movement detail reflects it. Anchor to the published
					// next stop and a plausible run, never to the poll clock.
					reported := report.station == f.Code && report.departed && now-report.at <= 90 &&
						depart <= report.at && next.BaseA > now
					if depart >= f.A && ((depart >= now && depart >= f.D) || reported) {
						f.D = depart
						p.InferredDeparture = true
						if reported && depart < now {
							p.ReportedDeparture = f.Code
						}
						p.Adjusted = true
						p.Unresolved = false
					}
				}
			}
			if p.Unresolved {
				return p
			}
		}
	}
	// Preserve published expectations unless a confirmed movement or overdue
	// departure contradicts them. Learned medians are fallback values, not floors.
	// A confirmed current-stop arrival with missing dwell may be repaired separately.
	for i := range p.Stops {
		f := &p.Stops[i]
		if i < lastIndex {
			continue
		}
		a, d := f.A, f.D
		dwell := int64(0)
		if f.BaseA > 0 && f.BaseD >= f.BaseA {
			dwell = f.BaseD - f.BaseA
		}
		if i > 0 && i > lastIndex {
			prev := p.Stops[i-1]
			if !f.ActualA && f.A <= prev.D && (prev.ActualD || (prev.BaseD > 0 && prev.D > prev.BaseD)) {
				run := int64(0)
				if prev.BaseD > 0 && f.BaseA >= prev.BaseD {
					run = f.BaseA - prev.BaseD
				}
				if run == 0 {
					run = t.Runs[prev.Code+"/"+f.Code].median()
				}
				f.A = max(f.A, prev.D+run)
			}
		}
		if !f.ActualD {
			if (f.ActualA && i != lastIndex) || f.A > a {
				f.D = max(f.D, f.A+dwell)
			}
		}
		if f.A != a || f.D != d {
			p.Adjusted = true
		}
	}
	if x.State == "departure overdue" || x.State == "unconfirmed" || x.State == "stale" {
		p.Uncertainty = 150
	}
	return p
}

// Queue constraints apply only to same-direction services with confirmed order
// on a shared portion of the passenger corridor. No inferred signal aspects.
func (t *Tracker) constrain(plans []*Plan) {
	for _, dir := range []string{"N", "S"} {
		q := []*Plan{}
		for _, p := range plans {
			if p.X.Direction == dir && p.OrderKnown && p.X.State != "stale" && p.X.State != "unconfirmed" && p.X.State != "completed" && !p.Unresolved {
				q = append(q, p)
			}
		}
		sort.Slice(q, func(i, j int) bool {
			a, b := q[i].X, q[j].X
			if a.Position == b.Position {
				if a.LastEvent == b.LastEvent {
					return a.ID < b.ID
				}
				return a.LastEvent < b.LastEvent
			}
			if dir == "S" {
				return a.Position > b.Position
			}
			return a.Position < b.Position
		})
		for i := 1; i < len(q); i++ {
			f := q[i]
			for j := i - 1; j >= 0; j-- {
				lead := q[j]
				if lead.X.Position == f.X.Position || (lead.X.State != "at station" && lead.X.State != "departure overdue" && !lead.Adjusted) {
					continue
				}
				delta := int64(0)
				shared := false
				for k := range f.Stops {
					s := &f.Stops[k]
					if s.ActualA || s.ActualD || (dir == "S" && stations[s.Code] < lead.X.Position) || (dir == "N" && stations[s.Code] > lead.X.Position) {
						continue
					}
					if delta > 0 {
						s.A += delta
						s.D += delta
					}
					for _, l := range lead.Stops {
						if l.Code != s.Code {
							continue
						} // only future shared stops, no assumed junction priority
						if !l.ActualD && s.A < l.D {
							shift := l.D - s.A
							s.A += shift
							s.D += shift
							delta += shift
							shared = true
						}
						break
					}
				}
				if shared {
					f.Adjusted = true
					f.X.Ahead = lead.X.ID
					f.Uncertainty = max(f.Uncertainty, 90)
					break
				}
			}
		}
	}
}
