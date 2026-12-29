package native

import (
	"math"
	"sort"
	"strings"
)

type scheduledDirectionMark struct {
	code, kind string
	order      int
	km         float64
	a, d       int64
}
type directionBoardMark struct {
	km float64
	at int64
}

// Only the documented current movement route counts. Verify strict station
// order and physically possible scheduled travel; do not use history as proof.
func documentedDirectionSchedule(stops []Stop, sign float64) ([]scheduledDirectionMark, bool) {
	var scheduled []scheduledDirectionMark
	for _, s := range stops {
		km, ok := ST[s.Code]
		if !ok || s.Order <= 0 || !directionalMovementKind(s.Kind) {
			continue
		}
		a, b := s.ScheduledA, s.ScheduledD
		if a <= 0 {
			a = b
		}
		if b <= 0 {
			b = a
		}
		if a > 0 && b >= a {
			scheduled = append(scheduled, scheduledDirectionMark{s.Code, s.Kind, s.Order, km, a, b})
		}
	}
	if len(scheduled) < 3 {
		return nil, false
	}
	sort.Slice(scheduled, func(i, j int) bool { return scheduled[i].order < scheduled[j].order })
	for i := 1; i < len(scheduled); i++ {
		a, b := scheduled[i-1], scheduled[i]
		distance := (b.km - a.km) * sign
		if a.order >= b.order || distance <= 0 || float64(b.a-a.d) < math.Max(10, distance*1000/35) {
			return nil, false
		}
	}
	return scheduled, true
}

func freshDirectionBoard(req Request, b Board) bool {
	wall := float64(req.Epoch + int64(req.UTCOffset))
	received := float64(b.Seen + int64(req.UTCOffset))
	source := boardSourceClock(b.SourceTime)
	return b.Seen > 0 && received <= wall && source > 0 && source <= received && math.Max(wall-received, wall-source) <= 90
}

// An actual movement at one station is not a direction measurement. Earlier
// identity recovery is allowed only if documented route order, the current
// running direction field, and a fresh coherent downstream board batch agree.
// It is a forecast correction, not an actual passage or gate observation.
func (d *Day) corroboratedApproachDirection(t Train, req Request) bool {
	return d.corroboratedRouteBoardDirection(t, req, false)
}

// An explicit non-running status can survive the first actual arrival at the
// documented corridor entry. That arrival and a consistent future timetable
// and board batch can prove route identity, but never a departure or position.
func (d *Day) corroboratedRouteBoardDirection(t Train, req Request, allowOriginArrival bool) bool {
	return d.routeBoardDirection(t, req, allowOriginArrival, false)
}

// A stale source row may still document the exact service route. This is
// used only to correct an already retained contradictory identity after
// independent, fresh ordered station boards corroborate the restored field.
// It never renews timing evidence or invents a movement.
func (d *Day) routeBoardDirection(t Train, req Request, allowOriginArrival, staleRoute bool) bool {
	issue := req.Epoch
	originArrival := allowOriginArrival && t.CurrentStatus == "N"
	currentLimit, detailLimit := int64(90), int64(120)
	if staleRoute {
		currentLimit, detailLimit = 600, 600
		if t.CurrentStatus != "R" || issue-t.LastCurrent <= 90 && issue-t.LastDetail <= 120 {
			return false
		}
	}
	if !validGateDirection(t.Direction) || (!originArrival && t.CurrentStatus != "R") || t.MovementEmpty ||
		t.LastCurrent <= 0 || t.LastCurrent > issue || issue-t.LastCurrent > currentLimit ||
		t.LastDetail <= 0 || t.LastDetail > issue || issue-t.LastDetail > detailLimit {
		return false
	}
	sign := 1.0
	if t.Direction == "N" {
		sign = -1
	}
	scheduled, ok := documentedDirectionSchedule(t.Stops, sign)
	if !ok {
		return false
	}
	var observed []confirmedDirectionMark
	for _, s := range t.Stops {
		km, ok := ST[s.Code]
		if !ok || s.Order <= 0 || !directionalMovementKind(s.Kind) {
			continue
		}
		aa, dd := s.Arrival, s.Departure
		if aa > issue || dd > issue || aa > 0 && dd > 0 && dd < aa {
			return false
		}
		if at := max(aa, dd); at > 0 {
			observed = append(observed, confirmedDirectionMark{s.Order, km, at})
		}
	}
	if len(observed) > 1 || originArrival && len(observed) != 1 || staleRoute && len(observed) != 0 {
		return false
	}
	hasActual := len(observed) == 1
	var last confirmedDirectionMark
	if hasActual {
		last = observed[0]
		if issue-last.at > 180 {
			return false
		}
		if originArrival {
			first := scheduled[0]
			if first.kind != "O" || first.order != last.order || first.km != last.km {
				return false
			}
			for _, s := range t.Stops {
				if s.Code == first.code && (s.Arrival <= 0 || s.Departure != 0) {
					return false
				}
			}
		}
	}
	// No prior actual corridor movement may support the opposite direction.
	// Stored stamps are actual, not inferred board transitions.
	var prior []directionBoardMark
	for k, events := range d.State.Stamps[t.ID] {
		km, ok := ST[k.Code]
		if !ok {
			continue
		}
		for _, s := range events {
			if s.At <= float64(issue+int64(req.UTCOffset)) && s.Time > 0 && s.Time <= float64(issue+int64(req.UTCOffset)) {
				prior = append(prior, directionBoardMark{km, int64(s.Time)})
			}
		}
	}
	// Before any observed movement, require three boards independently
	// bracketing the future crossing. Never discard prior actual progress
	// merely because the current movement reply dropped its stamps.
	if !hasActual && len(prior) > 0 {
		return false
	}
	sort.Slice(prior, func(i, j int) bool { return prior[i].at < prior[j].at })
	for i := 1; i < len(prior); i++ {
		a, b := prior[i-1], prior[i]
		if a.km != b.km && (b.at <= a.at || (b.km-a.km)*sign < 0) {
			return false
		}
	}
	seenStations := map[string]bool{}
	var boards []directionBoardMark
	location := ""
	var batchSeen int64
	for _, b := range t.Boards {
		km, known := ST[b.Station]
		if !known || hasActual && (km-last.km)*sign <= 0 || b.ExpectedArrival <= issue-15 || b.ExpectedArrival > issue+2100 || !hasActual && b.ExpectedArrival <= issue+15 {
			continue
		}
		if !freshDirectionBoard(req, b) && !((originArrival || staleRoute) && freshSameSecondOriginBoard(req, b)) {
			continue
		}
		// Only stations independently present in the documented route.
		present := false
		for _, s := range scheduled {
			if s.km == km && (!hasActual || s.order > last.order) {
				if originArrival && math.Abs(float64(b.ExpectedArrival-s.a)) > 120 {
					return false
				}
				present = true
				break
			}
		}
		if !present {
			continue
		}
		text := strings.ToLower(strings.TrimSpace(b.LastLocation))
		if originArrival {
			// No movement text is expected from the still-not-running
			// board snapshot. If it reports movement, use ordinary actual
			// and board proofs rather than this conflicting-status branch.
			if text != "" {
				return false
			}
		} else if text == "" {
			continue
		}
		if staleRoute {
			if batchSeen != 0 && b.Seen != batchSeen {
				return false
			}
			batchSeen = b.Seen
		}
		if location == "" {
			location = text
		} else if location != text {
			return false
		}
		if seenStations[b.Station] {
			return false
		}
		seenStations[b.Station] = true
		boards = append(boards, directionBoardMark{km, b.ExpectedArrival})
	}
	if len(boards) < 2 || (!hasActual || originArrival) && len(boards) < 3 {
		return false
	}
	sort.Slice(boards, func(i, j int) bool { return boards[i].km*sign < boards[j].km*sign })
	for i := 1; i < len(boards); i++ {
		a, b := boards[i-1], boards[i]
		distance := (b.km - a.km) * sign
		if distance <= 0 || float64(b.at-a.at) < math.Max(10, distance*1000/35) {
			return false
		}
	}
	start := boards[0].km
	if hasActual {
		start = last.km
	}
	for _, cx := range CX {
		if (cx-start)*sign > 0 && (boards[len(boards)-1].km-cx)*sign > 0 {
			return true
		}
	}
	return false
}
