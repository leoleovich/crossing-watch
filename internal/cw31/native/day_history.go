package native

import (
	"crossingwatch/internal/cw31/trajectory"
	"math"
	"sort"
	"strings"
)

type boardLast struct {
	text          string
	firstReported float64
	lastReported  float64
	position      int
}

type evidenceBound struct {
	at float64
	k  Key
	hi float64
}

type tripAnchorIndex struct {
	direction string
	key       Key
}

type nearTrip struct {
	time float64
	t    *Trip
}

type sameDay struct {
	positionAnchor map[coordinateAnchorKey]float64
	ev             map[string]map[Key][]Stamp
	bound          map[string][]evidenceBound
	index          map[tripAnchorIndex][]nearTrip
}

// RebuildSameDay applies board transition logic to the actual issue history,
// before forming the same-day index. Board clues are kept separate from
// track-circuit stamps and thus cannot become observed gate triggers.
func (d *Day) RebuildSameDay() {
	s := d.State
	sd := &sameDay{positionAnchor: make(map[coordinateAnchorKey]float64), ev: make(map[string]map[Key][]Stamp, len(s.Stamps)), bound: make(map[string][]evidenceBound), index: make(map[tripAnchorIndex][]nearTrip)}
	order := make([]string, 0, len(s.Stamps))
	ensure := func(id string) map[Key][]Stamp {
		r := sd.ev[id]
		if r == nil {
			r = make(map[Key][]Stamp)
			sd.ev[id] = r
			order = append(order, id)
		}
		return r
	}
	past := append([]string(nil), s.StampIDs...)
	if len(past) != len(s.Stamps) {
		present := make(map[string]bool)
		for _, id := range past {
			present[id] = true
		}
		for _, id := range orderedKeys(s.Stamps) {
			if !present[id] {
				past = append(past, id)
			}
		}
	}
	for _, id := range past {
		r := ensure(id)
		for key, values := range s.Stamps[id] {
			r[key] = values
		}
	}
	d.entryMemo = nil
	last := make(map[string]boardLast)
	for _, b := range s.Boards {
		for _, id := range b.IDs {
			best := b.Rows[id].LatestLocation
			if best.SourceTime == 0 || best.SourceTime > b.At {
				continue
			}
			prev, had := last[id]
			if !had {
				prev.position = -1
			}
			if had && prev.text == best.LastLocation {
				if best.SourceTime > prev.lastReported {
					prev.lastReported = best.SourceTime
					last[id] = prev
				}
				continue
			}
			kind, name, _ := strings.Cut(best.LastLocation, " ")
			code := d.names[name]
			ev := "D"
			if kind == "Arrived" {
				ev = "A"
			}
			key := Key{Code: code, Event: ev}
			// A prior inferred departure must not reintroduce a departure
			// which was independently contradicted by a later true arrival.
			if ev == "D" && best.SourceTime <= s.ContradictedDepartureBoardBefore[id][code] {
				continue
			}
			if ev == "D" && len(s.ContradictedStamps[id][key]) > 0 {
				arrivals := s.Stamps[id][Key{Code: code, Event: "A"}]
				if len(arrivals) > 0 && best.SourceTime < arrivals[len(arrivals)-1].Time {
					continue
				}
			}
			seq := d.seqOf(id)
			pos := eventPosition(seq, key)
			if code == "" || (kind != "Arrived" && kind != "Departed") || pos < 0 {
				last[id] = boardLast{best.LastLocation, best.SourceTime, best.SourceTime, prev.position}
				continue
			}
			if prev.position >= 0 && pos <= prev.position {
				continue
			}
			fresh := !had || prev.position < 0 || best.SourceTime-prev.firstReported <= d.schedStep(id, seq, prev.position, pos)+150
			last[id] = boardLast{best.LastLocation, best.SourceTime, best.SourceTime, pos}
			if !fresh {
				sd.bound[id] = append(sd.bound[id], evidenceBound{b.At, key, best.SourceTime - 13})
				continue
			}
			r := ensure(id)
			old := r[key]
			stamped := false
			for _, v := range old {
				if v.At <= b.At {
					stamped = true
					break
				}
			}
			if !stamped {
				// Copy before modifying a slice shared with the real stamp store.
				clock := d.inferredBoardEventTime(id, key, b.At, best.SourceTime)
				if candidate, ok := d.coordinateDepartureTime(id, key, b.At, best.SourceTime, prev.lastReported, b.Rows[id], clock, seq, r); ok {
					sd.positionAnchor[coordinateAnchorKey{id, key, b.At}] = candidate
				}
				ns := append(append([]Stamp(nil), old...), Stamp{b.At, clock})
				sort.SliceStable(ns, func(i, j int) bool {
					if ns[i].At == ns[j].At {
						return ns[i].Time < ns[j].Time
					}
					return ns[i].At < ns[j].At
				})
				r[key] = ns
			}
		}
	}
	for _, id := range order {
		ev := sd.ev[id]
		dn := s.Meta[id].Direction
		if dn != "N" && dn != "S" {
			continue
		}
		fin, known := make(map[Key]float64, len(ev)), make(map[Key]float64, len(ev))
		for key, stamps := range ev {
			if len(stamps) == 0 {
				continue
			}
			fin[key], known[key] = stamps[len(stamps)-1].Time, stamps[0].At
		}
		tr := trajectory.NewTrip(id, dn, trainKind(serviceCode(id)), d.seqOf(id), fin, known)
		for key, at := range fin {
			ix := tripAnchorIndex{dn, key}
			sd.index[ix] = append(sd.index[ix], nearTrip{at, tr})
		}
	}
	for key, trips := range sd.index {
		sort.SliceStable(trips, func(i, j int) bool { return trips[i].time < trips[j].time })
		sd.index[key] = trips
	}
	d.same = sd
}

func (d *Day) anchor(id string, av float64) (Anchor, bool) {
	ev := d.same.ev[id]
	seq := d.seqOf(id)
	best := -1
	out := Anchor{}
	for key, stamps := range ev {
		pos := eventPosition(seq, key)
		if pos <= best {
			continue
		}
		for i := len(stamps) - 1; i >= 0; i-- {
			if stamps[i].At <= av {
				clock := stamps[i].Time
				if candidate, ok := d.same.positionAnchor[coordinateAnchorKey{id, key, stamps[i].At}]; ok && d.coordinateAnchorEnabled[id] {
					clock = candidate
				}
				best, out = pos, Anchor{Code: key.Code, Event: key.Event, Time: clock}
				break
			}
		}
	}
	return out, best >= 0
}

func (sd *sameDay) tripsNear(dn string, k Key, t, av float64) []*Trip {
	v := sd.index[tripAnchorIndex{dn, k}]
	lo := sort.Search(len(v), func(i int) bool { return v[i].time >= t-10800 })
	out := make([]*Trip, 0)
	for _, x := range v[lo:] {
		if x.time > av {
			break
		}
		if ka, ok := x.t.Known[k]; ok && ka <= av {
			out = append(out, x.t)
		}
	}
	return out
}

func (d *Day) sched(id, c string) [2]float64 {
	if v, ok := d.State.Schedule[id][c]; ok {
		return v
	}
	route, zero, _ := d.routeFor(id)
	v := route.Schedule[c]
	for i := range v {
		if v[i] != 0 {
			v[i] += zero
		}
	}
	return v
}

func (d *Day) originLateness(code, org string, scheduled, av float64) float64 {
	need := av - scheduled - 30
	var v []float64
	for _, lag := range d.originLag[[2]string{code, org}] {
		if lag >= need {
			v = append(v, lag)
		}
	}
	if len(v) == 0 {
		return math.Max(need, 0)
	}
	sort.Float64s(v)
	return math.Max(0, v[len(v)/2])
}
