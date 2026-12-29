package native

import (
	"math"
	"strings"
)

var defaultTargets = gateTargetKeys()

func (d *Day) TrainForecast(n float64, id string, targets []Key) map[Key]Estimate {
	fc, _ := d.trainForecast(n, id, targets)
	return fc
}

type originForecast struct {
	at, departure float64
	route         string
}

// How long ago the boards listed a row. The app keeps a train's older rows, with the positions
// and expected times they had, after they drop off the boards.
const (
	boardCurrentAge = 90  // s: the boards list the train now
	boardRecentAge  = 300 // s: listed recently; a train can drop off a board minutes before it leaves
)

// boardRowAge is how long before the issue the app saw a row and the provider stamped it, whichever
// is older; -1 if either is missing or after the issue.
func (d *Day) boardRowAge(row Board, n float64) float64 {
	seen := float64(row.Seen + d.boardOffset)
	source := boardSourceClock(row.SourceTime)
	if row.Seen <= 0 || seen > n || source <= 0 || source > seen {
		return -1
	}
	return math.Max(n-seen, n-source)
}

// currentBoardRow: the boards list this row now.
func (d *Day) currentBoardRow(row Board, n float64) bool {
	age := d.boardRowAge(row, n)
	return age >= 0 && age <= boardCurrentAge
}

// corroboratedLocalDeparture prevents a still-future local origin dropping solely
// because scheduled entry crossed the fifteen-minute abstention boundary. A
// forecast here remains timetable-based: it neither provides a movement anchor
// nor restarts a train from an origin it should already have left.
func (d *Day) corroboratedLocalDeparture(id, entry string, seq []string, sched map[string][2]float64, n float64) bool {
	if len(seq) < 2 || entry != seq[0] || sched[entry][1] <= n || d.cancelledOrigin[id] != 0 {
		return false
	}
	prior := d.previousOrigin[id]
	if prior.at <= 0 || n < prior.at || n-prior.at > 120 || prior.departure != sched[entry][1] ||
		prior.route != strings.Join(seq, "|") {
		return false
	}
	origin, downstream := false, false
	for _, row := range d.originBoards[id] {
		if !d.currentBoardRow(row, n) || !containsString(seq, row.Station) || row.LastLocation != "" {
			continue
		}
		if row.Station == entry {
			departure := float64(row.ExpectedDeparture + d.boardOffset)
			origin = origin || row.ExpectedDeparture > 0 && departure > n && math.Abs(departure-sched[entry][1]) <= 120
		} else if _, onCorridor := ST[row.Station]; onCorridor {
			arrival := float64(row.ExpectedArrival + d.boardOffset)
			want := sched[row.Station][0]
			downstream = downstream || row.ExpectedArrival > 0 && arrival > n && want > n && math.Abs(arrival-want) <= 120
		}
	}
	return origin && downstream
}

// originTimetableMismatch: a board at a not-yet-running service's origin that times its departure
// further than this from the timetable its code has in the history shows the history timetable is
// not the one running today (CW-07).
const originTimetableMismatch = 600 // s

// originBoardDeparture is the expected departure the most recently seen current board row at the
// origin gives a service that is not yet running (rows kept in originBoards).
func (d *Day) originBoardDeparture(id, org string, n float64) (float64, bool) {
	best, seen := 0.0, -1.0
	for _, row := range d.originBoards[id] {
		if row.Station != org || row.ExpectedDeparture <= 0 || row.LastLocation != "" || !d.currentBoardRow(row, n) {
			continue
		}
		if at := float64(row.Seen + d.boardOffset); at > seen {
			best, seen = float64(row.ExpectedDeparture+d.boardOffset), at
		}
	}
	return best, seen >= 0
}

// withNearbyDeparture binds crossing policy without making the trajectory
// estimator choose crossings or depend on the barrier solver.
func withNearbyDeparture(f *Forecaster) func(string, float64, Anchor, []string, string, string, map[string][2]float64, []Key, *float64, []Constraint, []*Trip) map[Key]Estimate {
	return func(id string, at float64, a Anchor, seq []string, direction, kind string, sched map[string][2]float64, targets []Key, soft *float64, hard []Constraint, same []*Trip) map[Key]Estimate {
		if direction != "S" {
			return f.PredictTrain(id, at, a, seq, direction, kind, sched, targets, soft, hard, same)
		}
		return f.PredictWithDepartureFloor(Key{Code: "SMONT", Event: "D"}, "sandymount", id, at, a, seq, direction, kind, sched, targets, soft, hard, same)
	}
}

func (d *Day) trainForecast(n float64, id string, targets []Key) (map[Key]Estimate, string) {
	dn := d.State.Meta[id].Direction
	if dn != "N" && dn != "S" {
		return nil, ""
	}
	code := serviceCode(id)
	kind, seq := trainKind(code), d.seqOf(id)
	if len(seq) == 0 {
		return nil, ""
	}
	sched := make(map[string][2]float64, len(seq))
	for _, c := range seq {
		if v := d.sched(id, c); v != [2]float64{} {
			sched[c] = v
		}
	}
	standard := len(targets) == 0
	if standard {
		targets = defaultTargets
	}
	targets = d.routeBoundTargets(n, id, targets)
	if len(targets) == 0 {
		return nil, ""
	}
	predict := d.forecaster.PredictTrain
	if standard && kind == "DART" && dn == "S" {
		predict = withNearbyDeparture(d.forecaster)
	}
	if d.same == nil {
		d.RebuildSameDay()
	}
	anchor, have := d.anchor(id, n)
	st := d.State.Current[id]
	if !have {
		org := seq[0]
		depart := sched[org][1]
		if depart == 0 {
			return nil, ""
		}
		if d.positionLoss && st.Status == "R" && d.cancelledOrigin[id] == 0 {
			// Most trains have no reported position, so a missing one says nothing about this
			// train. The boards still give its expected time at the corridor: start it there rather
			// than at its origin, and let similar trips carry it on to the crossings.
			if k, t, ok := d.boardExpectedEntry(n, id, seq); ok {
				same := d.same.tripsNear(dn, k, t, t)
				return predict(id, t, Anchor{Code: k.Code, Event: k.Event, Time: t}, seq, dn, kind, sched, targets, nil, nil, same), "board"
			}
		}
		// A running train without coordinates is suspect when others report theirs. When neither
		// boards nor coordinates place most trains, it is not, and is not withheld for it.
		if (st.Status != "R" || st.Lat == 0) && st.Status != "N" && !(d.positionLoss && d.coordinateLoss && st.Status == "R" && d.cancelledOrigin[id] == 0) {
			for _, c := range seq {
				if _, onCorridor := ST[c]; onCorridor {
					if entry := sched[c][0]; entry != 0 && entry-n < 900 &&
						!d.corroboratedLocalDeparture(id, c, seq, sched, n) {
						return nil, "abstain"
					}
					break
				}
			}
		}
		if useEntryEstimate {
			if t, entry, ok := d.entryEstimate(n, id); ok {
				k := Key{Code: entry, Event: "A"}
				same := d.same.tripsNear(dn, k, t, t)
				return predict(id, t, Anchor{Code: entry, Event: "A", Time: t}, seq, dn, kind, sched, targets, nil, nil, same), "entry"
			}
		}
		t0 := math.Max(depart+d.originLateness(code, org, depart, n), n)
		if b, ok := d.originBoardDeparture(id, org, n); ok && math.Abs(b-depart) > originTimetableMismatch {
			// The board at the origin times this service far from the timetable its code has in the
			// history (a weekend timetable, for example): that timetable is not today's. Start from the
			// board's expected departure rather than rolling the timetable departure on with the clock.
			t0 = math.Max(b, n)
		}
		k := Key{Code: org, Event: "D"}
		same := d.same.tripsNear(dn, k, t0, t0)
		return predict(id, t0, Anchor{Code: org, Event: "D", Time: t0}, seq, dn, kind, sched, targets, nil, nil, same), "origin"
	}
	k := Key{Code: anchor.Code, Event: anchor.Event}
	soft := n
	if l := len(d.State.Boards); l > 0 {
		soft = firstNonzero(d.State.Boards[l-1].Rows[id].Latest, n)
	}
	var constraints []Constraint
	if st.LastDetail != 0 && !st.MovementEmpty {
		pos := make(map[string]int, len(seq))
		for j, c := range seq {
			pos[c] = j
		}
		posA := 2 * pos[anchor.Code]
		if anchor.Event == "D" {
			posA++
		}
		for _, c := range seq {
			if _, onCorridor := ST[c]; !onCorridor {
				continue
			}
			for i, event := range [2]string{"A", "D"} {
				if 2*pos[c]+i <= posA {
					continue
				}
				tg := Key{Code: c, Event: event}
				seen := d.State.Stamps[id][tg]
				if len(seen) == 0 || seen[0].At > n {
					t := st.LastDetail - d.forecaster.P["move_lag"]
					constraints = append(constraints, Constraint{Key: tg, Lo: &t})
					break
				}
			}
			if len(constraints) != 0 {
				break
			}
		}
	}
	for _, b := range d.same.bound[id] {
		if b.at <= n {
			t := b.hi
			constraints = append(constraints, Constraint{Key: b.k, Hi: &t})
		}
	}
	if trial, ok := d.forwardClocks[id]; ok && trial.anchor == anchor {
		soft = trial.clock
	}
	same := d.same.tripsNear(dn, k, anchor.Time, n)
	return predict(id, n, anchor, seq, dn, kind, sched, targets, &soft, constraints, same), "event"
}

// Retain the identity of already published, still-future local origins only.
func (d *Day) rememberOriginWindows(n float64, result Result) {
	next := make(map[string]originForecast)
	for _, windows := range result.Windows {
		for _, window := range windows {
			if window.Unavailable || window.Start >= result.Epoch+1800 || window.End <= result.Epoch {
				continue
			}
			for _, m := range window.Members {
				if len(d.originBoards[m.ID]) == 0 || d.cancelledOrigin[m.ID] != 0 {
					continue
				}
				seq := d.seqOf(m.ID)
				if len(seq) > 0 {
					if depart := d.sched(m.ID, seq[0])[1]; depart > n {
						next[m.ID] = originForecast{n, depart, strings.Join(seq, "|")}
					}
				}
			}
		}
	}
	d.previousOrigin = next
}
