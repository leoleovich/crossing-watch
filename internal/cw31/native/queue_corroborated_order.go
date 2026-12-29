package native

import (
	"math"
	"sort"
)

// A fresh common station board must positively agree with the dated rank, not
// merely fail to contradict it. This is forecast evidence, never actual progress.
func (d *Day) boardQueueLeader(a, b string, n float64) (string, bool) {
	type expected struct{ t, source float64 }
	current := func(id string) map[string]expected {
		m := map[string]expected{}
		for _, row := range d.issueBoards[id] {
			if !d.currentBoardRow(row, n) {
				continue
			}
			t := firstNonzero(float64(row.ExpectedArrival), float64(row.ExpectedDeparture))
			if t <= 0 {
				continue
			}
			t += float64(d.boardOffset)
			if t < n || t > n+1800 {
				continue
			}
			source := boardSourceClock(row.SourceTime)
			if source > m[row.Station].source {
				m[row.Station] = expected{t, source}
			}
		}
		return m
	}
	x, y := current(a), current(b)
	leader := ""
	for c, u := range x {
		v, ok := y[c]
		if !ok {
			continue
		}
		gap := v.t - u.t
		rank := ""
		if gap >= 60 {
			rank = a
		} else if gap <= -60 {
			rank = b
		}
		if rank == "" {
			continue
		}
		if leader != "" && leader != rank {
			return "", false
		}
		leader = rank
	}
	return leader, leader != ""
}

type orderCrossingRows map[string]map[string]float64

// Include only supported future passages inside the displayed horizon.
func queueVisibleRows(in GateInput, w map[string][]GateWindow, held gateTimes) orderCrossingRows {
	rows := orderCrossingRows{}
	for _, cx := range CrossingOrder {
		rows[cx] = map[string]float64{}
		ambiguous := map[string]bool{}
		for _, window := range w[cx] {
			if window.Unsupported || window.Start >= in.Issue+1800 || window.End <= in.Issue {
				continue
			}
			for _, id := range window.IDs {
				if ambiguous[id] {
					continue
				}
				t, ok := coordinateVisiblePassage(in, held, cx, id)
				if !ok || t <= in.Issue || t > in.Issue+1800 {
					continue
				}
				if _, dup := rows[cx][id]; dup {
					delete(rows[cx], id)
					ambiguous[id] = true
					continue
				}
				rows[cx][id] = t
			}
		}
	}
	return rows
}

// A corroborated correction is only for a mixed, unobserved, distinct-origin
// pair that the current supported route actually predicts overtaking itself.
// A near-tie in raw passage order is essential; the gate solver must still
// satisfy its normal amber adjacency/locking and reopening constraints.
func (d *Day) corroboratedQueueAlternative(in GateInput, w map[string][]GateWindow, held gateTimes) (GateInput, queueTie, bool) {
	if in.queueRank.first != "" {
		return in, queueTie{}, false
	}
	n := in.Issue
	var found queueTie
	var visible orderCrossingRows
	type item struct {
		id string
		t  float64
	}
	for _, dir := range []string{"N", "S"} {
		route := gateRoute(dir)
		for ix, cx := range route {
			k := Key{Code: "cx", Event: cx}
			rows := []item{}
			for id, fc := range in.Forecasts {
				q, ok := fc[k]
				if !ok || in.Directions[id] != dir || q[0] < n+300 || q[0] > n+1800 {
					continue
				}
				rows = append(rows, item{id, q[0]})
			}
			sort.Slice(rows, func(i, j int) bool {
				if rows[i].t == rows[j].t {
					return rows[i].id < rows[j].id
				}
				return rows[i].t < rows[j].t
			})
			for j := 1; j < len(rows); j++ {
				a, b := rows[j-1], rows[j]
				if b.t-a.t > 60 || b.t <= a.t {
					continue
				}
				if (trainKind(serviceCode(a.id)) == "DART") == (trainKind(serviceCode(b.id)) == "DART") {
					continue
				}
				ma, mb := d.State.Meta[a.id], d.State.Meta[b.id]
				if ma.Origin == "" || mb.Origin == "" || ma.Origin == mb.Origin || len(d.State.Stamps[a.id]) > 0 || len(d.State.Stamps[b.id]) > 0 || len(in.Stamps[a.id]) > 0 || len(in.Stamps[b.id]) > 0 {
					continue
				}
				// An independently located corridor train owns its progression.
				anchored := false
				for _, id := range []string{a.id, b.id} {
					if z, ok := d.anchor(id, n); ok {
						if _, inside := ST[z.Code]; inside {
							anchored = true
						}
					}
				}
				if anchored {
					continue
				}
				leader, ok := d.queueScheduleLeader(a.id, b.id, cx, dir)
				if !ok || leader != b.id {
					continue
				}
				board, ok := d.boardQueueLeader(a.id, b.id, n)
				if !ok || board != leader {
					continue
				}
				if visible == nil {
					visible = queueVisibleRows(in, w, held)
				}
				va, oka := visible[cx][a.id]
				vb, okb := visible[cx][b.id]
				if !oka || !okb || va >= vb {
					continue
				}
				inversion := false
				for _, adj := range []int{ix - 1, ix + 1} {
					if adj < 0 || adj >= len(route) {
						continue
					}
					near := route[adj]
					u, uok := visible[near][a.id]
					v, vok := visible[near][b.id]
					qa, qaok := in.Forecasts[a.id][Key{Code: "cx", Event: near}]
					qb, qbok := in.Forecasts[b.id][Key{Code: "cx", Event: near}]
					if uok && vok && u > v && qaok && qbok && qa[0] > qb[0] {
						inversion = true
					}
				}
				if !inversion {
					continue
				}
				if found.first != "" {
					if found.first == b.id && found.second == a.id {
						continue
					}
					return in, queueTie{}, false
				}
				found = queueTie{first: b.id, second: a.id, crossing: cx}
			}
		}
	}
	if found.first == "" {
		return in, found, false
	}
	alt := in
	alt.queueRank = gateJoinPair{found.first, found.second}
	return alt, found, true
}

type routeInversion struct{ direction, c1, c2, a, b string }

func queueOrderInversions(in GateInput, rows orderCrossingRows) map[routeInversion]bool {
	out := map[routeInversion]bool{}
	for _, dir := range []string{"N", "S"} {
		route := gateRoute(dir)
		for i := 1; i < len(route); i++ {
			c1, c2 := route[i-1], route[i]
			ids := []string{}
			for id := range rows[c1] {
				if _, ok := rows[c2][id]; ok && in.Directions[id] == dir {
					ids = append(ids, id)
				}
			}
			sort.Strings(ids)
			for j, a := range ids {
				for _, b := range ids[j+1:] {
					if (rows[c1][a]-rows[c1][b])*(rows[c2][a]-rows[c2][b]) < 0 {
						out[routeInversion{dir, c1, c2, a, b}] = true
					}
				}
			}
		}
	}
	return out
}

// Keep the entire coupled route feasible. Merely moving a single crossing or
// producing a different unsupported span cannot qualify as an order repair.
func corroboratedOrderRepaired(in GateInput, old, new map[string][]GateWindow, oldHeld, newHeld gateTimes, tie queueTie) bool {
	a, b := queueVisibleRows(in, old, oldHeld), queueVisibleRows(in, new, newHeld)
	corrected := false
	for _, cx := range CrossingOrder {
		x, xok := a[cx][tie.first]
		y, yok := a[cx][tie.second]
		if !xok || !yok {
			continue
		}
		u, uok := b[cx][tie.first]
		v, vok := b[cx][tie.second]
		if !uok || !vok || u >= v {
			return false
		}
		corrected = corrected || x > y
	}
	if !corrected {
		return false
	}
	prev, next := queueOrderInversions(in, a), queueOrderInversions(in, b)
	for key := range next {
		if !prev[key] {
			return false
		}
	}
	return len(next) < len(prev) && !math.IsNaN(queueTieHoldCost(in, newHeld))
}
