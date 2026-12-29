package native

import (
	"math"
	"sort"
	"strings"
)

type confirmedDirectionMark struct {
	order int
	km    float64
	at    int64
}

func directionalMovementKind(kind string) bool {
	return kind == "S" || kind == "T" || kind == "O" || kind == "D"
}

// A confirmed change of direction is much stronger than a fluctuating board
// field: require two ordered, actual movements already available on this
// exact service, physical travel order, fresh live evidence, and a documented
// route that still approaches a crossing. No new movement stamp is generated.
func confirmedFutureCrossingDirection(t Train, issue int64, route []Stop) bool {
	if !validGateDirection(t.Direction) || t.CurrentStatus != "R" || t.MovementEmpty ||
		t.LastCurrent <= 0 || t.LastCurrent > issue || issue-t.LastCurrent > 120 ||
		t.LastDetail <= 0 || t.LastDetail > issue || issue-t.LastDetail > 120 {
		return false
	}
	sign := 1.0
	if t.Direction == "N" {
		sign = -1
	}
	var marks []confirmedDirectionMark
	for _, s := range t.Stops {
		km, ok := ST[s.Code]
		if !ok || s.Order <= 0 || !directionalMovementKind(s.Kind) {
			continue
		}
		a, b := s.Arrival, s.Departure
		if a > issue || b > issue || a > 0 && b > 0 && b < a {
			return false
		}
		at := max(a, b)
		if at > 0 {
			marks = append(marks, confirmedDirectionMark{s.Order, km, at})
		}
	}
	if len(marks) < 2 {
		return false
	}
	sort.Slice(marks, func(i, j int) bool { return marks[i].order < marks[j].order })
	for i := 1; i < len(marks); i++ {
		a, b := marks[i-1], marks[i]
		dt := float64(b.at - a.at)
		distance := (b.km - a.km) * sign
		if a.order >= b.order || distance <= 0 || dt < math.Max(10, distance*1000/35) {
			return false
		}
	}
	last := marks[len(marks)-1]
	if issue-last.at > 180 {
		return false
	}
	// A documented station on the remaining route must be on the other side
	// of a crossing. Do not repair unrelated services that terminate north of
	// the five road crossings or infer from a historical route alone.
	for _, part := range [][]Stop{t.Stops, route} {
		for _, s := range part {
			km, ok := ST[s.Code]
			if !ok || s.Order <= last.order || !directionalMovementKind(s.Kind) ||
				s.ScheduledA <= 0 && s.ScheduledD <= 0 || (km-last.km)*sign <= 0 {
				continue
			}
			for _, cx := range CX {
				if (cx-last.km)*sign > 0 && (km-cx)*sign > 0 {
					return true
				}
			}
		}
	}
	return false
}

// Clear only priors involving the service whose earlier direction was wrong.
// Other trains' closures and group history remain untouched.
func (e *Engine) forgetDirectionPriors(id string) {
	delete(e.dropout.tracks, id)
	delete(e.day.lastEntries, id)
	delete(e.day.entryMemo, id)
	delete(e.day.nearExitPrior, id)
	for _, h := range e.closingPrior {
		for key := range h.windows {
			for _, member := range strings.Split(key, "\x00") {
				if member == id {
					delete(h.windows, key)
					break
				}
			}
		}
	}
	for cx, ws := range e.groupingPrior.windows {
		keep := make([]GateWindow, 0, len(ws))
		for _, w := range ws {
			has := false
			for _, member := range w.IDs {
				has = has || member == id
			}
			if !has {
				keep = append(keep, w)
			}
		}
		e.groupingPrior.windows[cx] = keep
	}
	delete(e.groupingPrior.estimates, id)
	delete(e.groupingPrior.evidence, id)
	delete(e.groupingPrior.trains, id)
	for _, h := range e.groupingPrior.holds {
		delete(h, id)
	}
	for _, pairs := range e.narrowPrior.decision {
		for p := range pairs {
			if p.first == id || p.opposite == id {
				delete(pairs, p)
			}
		}
	}
	for _, pairs := range e.narrowPrior.joined {
		for p := range pairs {
			if p.first == id || p.opposite == id {
				delete(pairs, p)
			}
		}
	}
}

func (e *Engine) repairConfirmedDirections(req Request) int {
	if !req.Available || e.day == nil {
		return 0
	}
	at := float64(req.Epoch + int64(req.UTCOffset))
	if bs := e.day.State.Boards; len(bs) > 0 && at <= bs[len(bs)-1].At {
		return 0
	}
	repaired := 0
	for _, t := range req.Trains {
		old, ok := e.day.State.Meta[t.ID]
		if !ok || !validGateDirection(old.Direction) || old.Direction == t.Direction ||
			e.dropout.cancelled[t.ID] != 0 {
			continue
		}
		if !e.day.independentDirectionProof(t, req) {
			continue
		}
		// Keep the observed station stamps. The next normal Ingest/RebuildSameDay
		// interprets them using the physically corroborated direction.
		old.Direction = t.Direction
		if t.Origin != "" {
			old.Origin = t.Origin
		}
		if t.Destination != "" {
			old.Destination = t.Destination
		}
		e.day.State.Meta[t.ID] = old
		e.forgetDirectionPriors(t.ID)
		repaired++
	}
	return repaired
}
