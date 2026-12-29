package native

// Experimental: a dated timetable can corroborate an otherwise unresolved
// near-tie between two not-yet-observed DARTs converging from different origins.
// It must not override actual progression or a contradictory fresh board.
import (
	"math"
	"sort"
)

type queueTie struct {
	first, second, crossing string
	offsets                 map[string]float64
}

func liveTimetable(d *Day, id, code string) float64 {
	if a, ok := d.State.Schedule[id][code]; ok {
		return firstNonzero(a[1], a[0])
	}
	if r, ok := d.Routes[id]; ok {
		a := r.Schedule[code]
		v := firstNonzero(a[1], a[0])
		if v > 0 {
			return d.Zero + v
		}
	}
	return 0
}
func (d *Day) queueTimetableLeader(a, b, cx, dir string, n float64) (string, bool) {
	if len(d.State.Stamps[a]) > 0 || len(d.State.Stamps[b]) > 0 {
		return "", false
	}
	ma, mb := d.State.Meta[a], d.State.Meta[b]
	if trainKind(serviceCode(a)) != "DART" || trainKind(serviceCode(b)) != "DART" ||
		ma.Origin == "" || mb.Origin == "" || ma.Origin == mb.Origin {
		return "", false
	}
	// A corridor anchor is independent progress and owns the order.
	for _, id := range []string{a, b} {
		if anchor, ok := d.anchor(id, n); ok {
			if _, inside := ST[anchor.Code]; inside {
				return "", false
			}
		}
	}
	leader, ok := d.queueScheduleLeader(a, b, cx, dir)
	if !ok {
		return "", false
	}
	// Any valid current common board that clearly contradicts the scheduled
	// rank vetoes the weak prior. Never fabricate a station event.
	type expected struct{ t, source float64 }
	x := map[string]expected{}
	for _, r := range d.issueBoards[a] {
		if !d.currentBoardRow(r, n) {
			continue
		}
		t := firstNonzero(float64(r.ExpectedArrival), float64(r.ExpectedDeparture))
		s := boardSourceClock(r.SourceTime)
		if t > 0 && s > x[r.Station].source {
			x[r.Station] = expected{t, s}
		}
	}
	for _, r := range d.issueBoards[b] {
		old, ok := x[r.Station]
		if !ok || !d.currentBoardRow(r, n) {
			continue
		}
		t := firstNonzero(float64(r.ExpectedArrival), float64(r.ExpectedDeparture))
		if t > 0 && ((leader == a && t < old.t-30) || (leader == b && t > old.t+30)) {
			return "", false
		}
	}
	return leader, true
}

// Two dated shared approach markers support a consistent timetable order.
func (d *Day) queueScheduleLeader(a, b, cx, dir string) (string, bool) {
	sign := 1.0
	if dir == "N" {
		sign = -1
	}
	var common []string
	for _, c := range d.seqOf(a) {
		km, ok := ST[c]
		if ok && (CX[cx]-km)*sign > 0 && liveTimetable(d, a, c) > 0 && liveTimetable(d, b, c) > 0 {
			common = append(common, c)
		}
	}
	sort.Slice(common, func(i, j int) bool { return sign*ST[common[i]] > sign*ST[common[j]] })
	if len(common) < 2 {
		return "", false
	}
	g0 := liveTimetable(d, b, common[0]) - liveTimetable(d, a, common[0])
	g1 := liveTimetable(d, b, common[1]) - liveTimetable(d, a, common[1])
	leader := ""
	if g0 >= 60 && g1 >= 60 {
		leader = a
	} else if g0 <= -60 && g1 <= -60 {
		leader = b
	} else {
		return "", false
	}
	return leader, true
}

// Rank-only alternative: compare a whole route with a consistent dated
// timetable order when two DART trajectories are a genuine near tie. Do not
// change either raw trajectory or observation; the normal gate fit supplies
// any hold required by the 20-second road opening.
func (d *Day) queueTieAlternative(in GateInput) (GateInput, queueTie, bool) {
	var found queueTie
	n := in.Issue
	for _, dir := range []string{"N", "S"} {
		for _, cx := range gateRoute(dir) {
			key := Key{Code: "cx", Event: cx}
			type item struct {
				id string
				t  float64
			}
			var rows []item
			for id, fc := range in.Forecasts {
				q, ok := fc[key]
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
			for i := 1; i < len(rows); i++ {
				a, b := rows[i-1], rows[i]
				gap := b.t - a.t
				if gap > 60 {
					continue
				}
				leader, ok := d.queueTimetableLeader(a.id, b.id, cx, dir, n)
				if !ok || leader != b.id {
					continue
				}
				// The same pair can be corroborated at several crossings.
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
func queueTieHoldCost(in GateInput, held map[string]map[string]float64) float64 {
	cost := 0.0
	for _, cx := range CrossingOrder {
		for id, t := range held[cx] {
			if q, ok := in.Forecasts[id][Key{Code: "cx", Event: cx}]; ok && q[0] > in.Issue && q[0] <= in.Issue+1800 {
				cost += math.Abs(t - q[0])
			}
		}
	}
	return cost
}
