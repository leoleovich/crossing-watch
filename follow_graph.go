package main

import (
	"sort"
	"strings"
)

// These are forecast dependencies, not signalling or block occupancy data.
// An edge links only established same-direction DART order on a shared leg.
type followingService struct {
	plan      *Plan
	progress  float64
	lastEvent int64
}
type clearanceKey struct{ dir, station string }
type clearancePair struct{ direction, station, leader, follower string }
type clearanceSample struct{ observed, gap int64 }
type clearanceHistory map[clearancePair]clearanceSample

func along(km float64, dir string) float64 {
	if dir == "N" {
		return -km
	}
	return km
}

func serviceForGraph(p *Plan, now int64) (followingService, bool) {
	x := p.X
	if x.State == "stale" || x.State == "completed" || len(p.Stops) < 2 || (x.Direction != "N" && x.Direction != "S") {
		return followingService{}, false
	}
	if p.OrderKnown && x.PositionKnown && x.LastEvent > 0 && now-x.LastEvent <= 240 &&
		now >= x.LastEvent && x.State != "unconfirmed" {
		return followingService{p, along(x.Position, x.Direction), x.LastEvent}, true
	}
	// Independent station boards can establish relative order right after
	// startup, but not a passage time or the order of two trains at one spot.
	report := latestBoardProgress(x, now)
	km, ok := stations[report.station]
	if !ok || now-report.at > 90 || (x.PositionKnown && along(km, x.Direction) < along(x.Position, x.Direction)) {
		return followingService{}, false
	}
	return followingService{p, along(km, x.Direction), report.at}, true
}

func sameLeg(a *Plan, ai int, b *Plan, bi int) bool {
	// Adjacent matching station points provide route evidence. A shared
	// station alone is not enough to tie two paths across a junction.
	return ai > 0 && bi > 0 && a.Stops[ai-1].Code == b.Stops[bi-1].Code ||
		ai+1 < len(a.Stops) && bi+1 < len(b.Stops) && a.Stops[ai+1].Code == b.Stops[bi+1].Code
}

func observeClearance(trains map[string]*TrackedTrain, history clearanceHistory, now int64) map[clearanceKey]int64 {
	type visit struct {
		train          string
		arrive, depart int64
	}
	visits := map[clearanceKey][]visit{}
	for id, x := range trains {
		if !strings.EqualFold(x.Kind, "DART") || (x.Direction != "N" && x.Direction != "S") {
			continue
		}
		for code, s := range x.Stops {
			if s.Arrival <= 0 || s.Departure <= s.Arrival || s.Departure > now || now-s.Departure > 5400 {
				continue
			}
			k := clearanceKey{x.Direction, code}
			visits[k] = append(visits[k], visit{id, s.Arrival, s.Departure})
		}
	}
	for k, vs := range visits {
		sort.Slice(vs, func(i, j int) bool {
			if vs[i].arrive != vs[j].arrive {
				return vs[i].arrive < vs[j].arrive
			}
			return vs[i].train < vs[j].train
		})
		for i := 1; i < len(vs); i++ {
			a, b := vs[i-1], vs[i]
			gap := b.arrive - a.depart
			// Learn only from actual consecutive visits, including
			// overlapping visits as evidence against positive clearance.
			// Long gaps don't tell us the minimum possible following time.
			if gap >= -90 && gap <= 360 {
				history[clearancePair{k.dir, k.station, a.train, b.train}] = clearanceSample{b.arrive, gap}
			}
		}
	}
	values := map[clearanceKey][]int64{}
	for k, s := range history {
		if now-s.observed > 5400 {
			delete(history, k)
			continue
		}
		key := clearanceKey{k.direction, k.station}
		values[key] = append(values[key], s.gap)
	}
	out := map[clearanceKey]int64{}
	for k, v := range values {
		if len(v) < 4 {
			continue
		}
		sort.Slice(v, func(i, j int) bool { return v[i] < v[j] })
		// Lower quartile, bounded; not the average timetable headway.
		out[k] = max(-30, min(45, v[(len(v)-1)/4]))
	}
	return out
}

func (t *Tracker) followGraph(plans []*Plan, now int64) int {
	if t.FollowClearance == nil {
		t.FollowClearance = clearanceHistory{}
	}
	clearance := observeClearance(t.Trains, t.FollowClearance, now)
	queued := 0
	for _, dir := range []string{"N", "S"} {
		var lane []followingService
		for _, p := range plans {
			if p.X.Direction != dir || !strings.EqualFold(p.X.Kind, "DART") {
				continue
			}
			if s, ok := serviceForGraph(p, now); ok {
				lane = append(lane, s)
			}
		}
		sort.Slice(lane, func(i, j int) bool {
			a, b := lane[i], lane[j]
			if a.progress != b.progress {
				return a.progress > b.progress
			}
			if a.lastEvent != b.lastEvent {
				return a.lastEvent < b.lastEvent
			}
			return a.plan.X.ID < b.plan.X.ID
		})
		for i := 1; i < len(lane); i++ {
			f := lane[i]
			if f.plan.Unresolved {
				continue
			}
			var added int64
			for k := range f.plan.Stops {
				s := &f.plan.Stops[k]
				if s.ActualA || s.ActualD {
					added = 0 // a fresh actual is a new anchor
					continue
				}
				s.A += added
				s.D += added
				for j := i - 1; j >= 0; j-- {
					l := lane[j]
					if l.progress <= f.progress ||
						along(stations[s.Code], dir) < l.progress {
						continue
					}
					found := false
					for m, ls := range l.plan.Stops {
						if ls.Code != s.Code || !sameLeg(f.plan, k, l.plan, m) {
							continue
						}
						found = true
						if l.plan.Unresolved || l.plan.QueueBlockedAt != "" {
							// A recently observed hold with no departure time
							// is not an ETA. Only carry it to followers actually
							// approaching its leg, never the entire route.
							holdAt := l.plan.QueueBlockedAt
							if holdAt == "" && l.plan.X.State == "departure overdue" && now-l.lastEvent <= 150 {
								holdAt = l.plan.X.LastLocation
							}
							if holdAt != "" && along(stations[s.Code], dir) >= along(stations[holdAt], dir) && s.A <= now+120 && f.plan.QueueBlockedAt == "" {
								f.plan.QueueBlockedAt = s.Code
								f.plan.X.Ahead = l.plan.X.ID
								f.plan.Uncertainty = max(f.plan.Uncertainty, 150)
							}
							break
						}
						// No hard data for an overtake or an exact block
						// length. Require observed clearance before adding
						// a station margin; otherwise enforce only event order.
						floor := ls.A
						if gap, ok := clearance[clearanceKey{dir, s.Code}]; ok {
							floor = max(floor, ls.D+gap)
						}
						if floor > s.A && floor-s.A <= 240 && added+floor-s.A <= 240 {
							shift := floor - s.A
							s.A += shift
							s.D += shift
							added += shift
							f.plan.QueuedOnPath = true
							f.plan.Adjusted = true
							f.plan.Uncertainty = max(f.plan.Uncertainty, 90)
							f.plan.X.Ahead = l.plan.X.ID
						}
						break
					}
					if found {
						break
					} // nearest compatible lead service on this leg
				}
			}
			if f.plan.QueuedOnPath || f.plan.QueueBlockedAt != "" {
				queued++
			}
		}
	}
	return queued
}

// A crossing is another point on the same route. After any timing calibration,
// preserve established order there and carry the resulting shift forward.
type crossingProgress struct {
	direction string
	position  float64
}

func (t *Tracker) projectOrder(plans []*Plan, now int64) {
	t.CrossingOrder = make(map[string]crossingProgress)
	for _, p := range plans {
		s, ok := serviceForGraph(p, now)
		if !ok {
			continue
		}
		// Outside this physically shared portion the station list alone
		// cannot establish track or junction order for mixed service types.
		lo, hi := along(stations["PERSE"], p.X.Direction), along(stations["BTSTN"], p.X.Direction)
		if s.progress < min(lo, hi) || s.progress > max(lo, hi) {
			continue
		}
		t.CrossingOrder[p.X.ID] = crossingProgress{p.X.Direction, s.progress}
	}
}

func (t *Tracker) constrainCrossingOrder(pred map[string][]Train, now int64) int {
	adjusted := 0
	for _, dir := range []string{"S", "N"} {
		carry := make(map[string]int64)
		for index := range crossings {
			if dir == "N" {
				index = len(crossings) - 1 - index
			}
			c := crossings[index]
			v := pred[c.ID]
			var ordered []int
			for i := range v {
				tr := &v[i]
				if tr.Direction != dir {
					continue
				}
				if tr.ETA <= now || strings.HasPrefix(tr.Basis, observedPassageBasis) {
					delete(carry, tr.ID)
					continue
				}
				if p, ok := t.CrossingOrder[tr.ID]; ok && p.direction == dir && p.position < along(c.Km, dir) {
					ordered = append(ordered, i)
				}
			}
			sort.Slice(ordered, func(i, j int) bool {
				a, b := v[ordered[i]], v[ordered[j]]
				pa, pb := t.CrossingOrder[a.ID].position, t.CrossingOrder[b.ID].position
				if pa != pb {
					return pa > pb
				}
				return a.ID < b.ID
			})
			var frontETA int64
			var frontPosition float64
			for offset := 0; offset < len(ordered); {
				pos := t.CrossingOrder[v[ordered[offset]].ID].position
				last := offset
				var groupETA int64
				for last < len(ordered) && t.CrossingOrder[v[ordered[last]].ID].position == pos {
					tr := &v[ordered[last]]
					before := tr.ETA
					tr.ETA += carry[tr.ID]
					if frontETA > tr.ETA && frontPosition > pos && carry[tr.ID]+frontETA-tr.ETA <= 240 {
						carry[tr.ID] += frontETA - tr.ETA
						tr.ETA = frontETA
					}
					if tr.ETA > before {
						tr.Basis += " · following train ahead"
						tr.Uncertainty = max(tr.Uncertainty, 90)
						adjusted++
					}
					groupETA = max(groupETA, tr.ETA)
					last++
				}
				if groupETA > frontETA {
					frontETA, frontPosition = groupETA, pos
				}
				offset = last
			}
		}
	}
	return adjusted
}
