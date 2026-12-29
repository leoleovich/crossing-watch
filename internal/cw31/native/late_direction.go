package native

import (
	"crossingwatch/internal/corridor"
	"math"
	"sort"
	"strings"
)

func documentedRouteStop(kind string) bool {
	return kind == "S" || kind == "T" || kind == "O" || kind == "D"
}

func freshDirectionRow(t Train, issue int64, currentAge ...int64) bool {
	return freshDirectionRowWithDetailAge(t, issue, 120, currentAge...)
}
func freshDirectionRowWithDetailAge(t Train, issue, detailAge int64, currentAge ...int64) bool {
	maxAge := int64(90)
	if len(currentAge) > 0 {
		maxAge = currentAge[0]
	}
	return validGateDirection(t.Direction) && !t.MovementEmpty &&
		t.LastCurrent > 0 && issue >= t.LastCurrent && issue-t.LastCurrent <= maxAge &&
		t.LastDetail > 0 && issue >= t.LastDetail && issue-t.LastDetail <= detailAge
}

type directionMark struct {
	at int64
	km float64
}

// Actual stamp order is assessed separately from timetable order.
func directionMovementProof(t Train, issue int64) (progress, consistent bool, last directionMark) {
	var marks []directionMark
	for _, s := range t.Stops {
		km, ok := ST[s.Code]
		if !ok || !documentedRouteStop(s.Kind) {
			continue
		}
		for _, at := range []int64{s.Arrival, s.Departure} {
			if at > 0 && at <= issue {
				marks = append(marks, directionMark{at, km})
			}
		}
	}
	sort.Slice(marks, func(i, j int) bool { return marks[i].at < marks[j].at })
	if len(marks) > 0 {
		last = marks[len(marks)-1]
	}
	for i := 1; i < len(marks); i++ {
		a, b := marks[i-1], marks[i]
		if b.km == a.km {
			continue
		}
		if b.at == a.at || (t.Direction == "N" && b.km > a.km) || (t.Direction == "S" && b.km < a.km) {
			return false, false, last
		}
		progress = true
	}
	return progress, true, last
}

// A newly populated direction must agree with at least two distinct actual
// operator movements along the same corridor, with no contradictory order.
// This is an identity correction, not a station or barrier timing inference.
func corroboratedDirection(t Train, issue int64, currentAge ...int64) bool {
	if !freshDirectionRow(t, issue, currentAge...) || t.CurrentStatus != "R" {
		return false
	}
	progress, consistent, last := directionMovementProof(t, issue)
	return progress && consistent && last.at > 0 && issue-last.at <= 240
}

// Alternatively, an independently ordered, fresh, same-service timetable
// can confirm direction before a train reaches its first actual marker.
// It establishes route identity only. All timing still uses the forecaster.
func corroboratedScheduledDirection(old TrainMeta, t Train, issue int64, currentAge ...int64) bool {
	return corroboratedScheduledDirectionWithDetailAge(old, t, issue, 120, currentAge...)
}

func corroboratedScheduledDirectionWithDetailAge(old TrainMeta, t Train, issue, detailAge int64, currentAge ...int64) bool {
	// The ordered timetable is more durable than a movement report. Its
	// bounded proof may outlive the 120s actual-stamp freshness threshold
	// only when the caller has independently confirmed a live service.
	if !freshDirectionRowWithDetailAge(t, issue, detailAge, currentAge...) || (t.CurrentStatus != "N" && t.CurrentStatus != "R") ||
		old.Code == "" || t.Code != old.Code || strings.TrimSpace(t.Origin) == "" || strings.TrimSpace(t.Destination) == "" ||
		(old.Origin != "" && !strings.EqualFold(strings.TrimSpace(old.Origin), strings.TrimSpace(t.Origin))) ||
		(old.Destination != "" && !strings.EqualFold(strings.TrimSpace(old.Destination), strings.TrimSpace(t.Destination))) {
		return false
	}
	_, consistent, last := directionMovementProof(t, issue)
	if !consistent {
		return false
	}
	type scheduledMark struct {
		order int
		a, d  int64
		km    float64
	}
	var route []scheduledMark
	seen := map[string]bool{}
	for _, s := range t.Stops {
		km, ok := ST[s.Code]
		if !ok {
			continue
		}
		if !documentedRouteStop(s.Kind) || s.Order <= 0 || seen[s.Code] || s.Arrival > issue || s.Departure > issue {
			return false
		}
		a, d := s.ScheduledA, s.ScheduledD
		if a == 0 {
			a = d
		}
		if d == 0 {
			d = a
		}
		if a <= 0 || d < a {
			return false
		}
		seen[s.Code] = true
		route = append(route, scheduledMark{s.Order, a, d, km})
	}
	if len(route) < 3 {
		return false
	}
	sort.Slice(route, func(i, j int) bool { return route[i].order < route[j].order })
	for i := 1; i < len(route); i++ {
		a, b := route[i-1], route[i]
		if a.order >= b.order || a.d > b.a || a.km == b.km || (t.Direction == "N" && b.km > a.km) || (t.Direction == "S" && b.km < a.km) {
			return false
		}
	}
	end := route[len(route)-1]
	if end.d <= issue {
		return false
	}
	// At least one real mapped road crossing must lie between scheduled
	// stations and remain ahead of the last actual marker, if supplied.
	start := route[0]
	for _, km := range CX {
		if !(start.km < km && km < end.km || end.km < km && km < start.km) {
			continue
		}
		if last.at == 0 || (t.Direction == "N" && last.km > km) || (t.Direction == "S" && last.km < km) {
			return true
		}
	}
	return false
}

// Retain an established direction when the current feed drops only that
// field, but still corroborates the exact same service and direction from
// fresh operator route/movement information. Copy the request; raw
// diagnostics and existing observed event records remain unchanged.
func (d *Day) resolveMissingCurrentDirections(req Request) (Request, map[string]string) {
	if d == nil || d.State == nil || !req.Available {
		return req, nil
	}
	var resolved map[string]string
	for i, t := range req.Trains {
		if t.Direction != "" {
			continue
		}
		old, known := d.State.Meta[t.ID]
		if !known || !validGateDirection(old.Direction) || old.Code == "" || t.Code != old.Code ||
			(old.Origin != "" && t.Origin != "" && !strings.EqualFold(strings.TrimSpace(old.Origin), strings.TrimSpace(t.Origin))) ||
			(old.Destination != "" && t.Destination != "" && !strings.EqualFold(strings.TrimSpace(old.Destination), strings.TrimSpace(t.Destination))) {
			continue
		}
		q := t
		q.Direction = old.Direction
		detailAge := int64(120)
		if q.Kind == "DART" && q.CurrentStatus == "R" && finite(q.ReportedLat) && finite(q.ReportedLon) && q.ReportedLat != 0 && q.ReportedLon != 0 && sameDirectionEndpoint(old.Origin, q.Origin) && sameDirectionEndpoint(old.Destination, q.Destination) {
			detailAge = 180
		}
		if !corroboratedDirection(q, req.Epoch, directionIdentityMaxAge) && !corroboratedScheduledDirectionWithDetailAge(old, q, req.Epoch, detailAge, directionIdentityMaxAge) && !d.corroboratedMissingDirectionBoards(old, q, req.Epoch, req.UTCOffset) {
			continue
		}
		if resolved == nil {
			resolved = make(map[string]string)
			req.Trains = append([]Train(nil), req.Trains...)
		}
		req.Trains[i] = q
		resolved[t.ID] = q.Direction
	}
	return req, resolved
}

// When a fresh running DART has temporarily lost its detail rows, two
// concordant downstream board reports and the independent station-coded
// coordinate can support the previously known direction. This completes
// identity only; it creates no event or physical gate observation.
func (d *Day) corroboratedMissingDirectionBoards(old TrainMeta, t Train, issue int64, offset int) bool {
	return d.corroboratedDirectionBoardRoute(old, t, issue, offset, d.seqOf(t.ID), false)
}

func (d *Day) corroboratedDirectionBoardRoute(old TrainMeta, t Train, issue int64, offset int, route []string, sameSecond bool) bool {
	if t.Kind != "DART" || t.CurrentStatus != "R" || !validGateDirection(t.Direction) ||
		t.LastCurrent <= 0 || t.LastCurrent > issue || issue-t.LastCurrent > 60 ||
		old.Origin == "" || old.Destination == "" || !strings.EqualFold(old.Origin, t.Origin) || !strings.EqualFold(old.Destination, t.Destination) {
		return false
	}
	station := reportedStation(t)
	seq := directionalProofRoute(route, t.Direction)
	at := directionStationIndex(seq, station)
	if station == "" || at < 0 {
		return false
	}
	_, consistent, last := directionMovementProof(t, issue)
	if !consistent || (last.at > 0 && ((t.Direction == "N" && last.km < ST[station]) || (t.Direction == "S" && last.km > ST[station]))) {
		return false
	}
	type proof struct {
		source  float64
		station string
		phase   string
		pos     int
		eta     int64
	}
	var good []proof
	wall := float64(issue + int64(offset))
	latest := 0.0
	for _, b := range t.Boards {
		source := boardSourceClock(b.SourceTime)
		seen := float64(b.Seen + int64(offset))
		if source <= 0 || (source > seen && !(sameSecond && math.Floor(source) == seen)) || seen > wall || wall-source > 90 || wall-seen > 90 {
			continue
		}
		phase, name, ok := strings.Cut(b.LastLocation, " ")
		p := directionStationIndex(seq, b.Station)
		eta := b.ExpectedArrival
		if eta == 0 {
			eta = b.ExpectedDeparture
		}
		if !ok || (phase != "Arrived" && phase != "Departed") || p < 0 {
			continue
		}
		if source > latest {
			latest = source
		}
		good = append(good, proof{source, d.names[name], phase, p, eta})
	}
	// Compare a coherent batch, not accumulated old boards.
	by := map[int]proof{}
	phase := ""
	for _, p := range good {
		if latest-p.source > 10 || wall-p.source > 45 {
			continue
		}
		if p.station != station || (phase != "" && phase != p.phase) {
			return false
		}
		phase = p.phase
		if p.pos <= at || p.eta <= issue || p.eta > issue+3600 {
			continue
		}
		if q, ok := by[p.pos]; ok && q.eta != p.eta {
			return false
		}
		by[p.pos] = p
	}
	if len(by) < 2 {
		return false
	}
	order := make([]int, 0, len(by))
	for p := range by {
		order = append(order, p)
	}
	sort.Ints(order)
	for i := 1; i < len(order); i++ {
		if by[order[i-1]].eta >= by[order[i]].eta {
			return false
		}
	}
	// The board destinations must genuinely span an upcoming monitored road.
	for _, km := range CX {
		up, down, ok := corridor.Bracket(t.Direction, km, seq)
		if ok && directionStationIndex(seq, up) >= at && directionStationIndex(seq, down) <= order[len(order)-1] {
			return true
		}
	}
	return false
}

// Geometry-only canonicalization: the provider sometimes includes adjacent
// platform and timing-point rows at one station. Collapse an identical
// adjacent station for direction proof only, never for movement timing.
// Reject repeated non-adjacent stations or reversed corridor order.
func directionalProofRoute(seq []string, dir string) []string {
	var out []string
	last := ""
	seen := map[string]bool{}
	for _, c := range seq {
		if c == last {
			continue
		}
		last = c
		km, ok := ST[c]
		if !ok {
			continue
		}
		if seen[c] {
			return nil
		}
		if len(out) > 0 {
			prev := ST[out[len(out)-1]]
			if km == prev || (dir == "N" && km > prev) || (dir == "S" && km < prev) {
				return nil
			}
		}
		seen[c] = true
		out = append(out, c)
	}
	return out
}

// Identity metadata can be recovered over at most two nominal acquisition
// cycles, independently of any timing/dropout model.
const directionIdentityMaxAge = 120

func directionStationIndex(seq []string, station string) int {
	idx := -1
	for i, c := range seq {
		if c == station {
			if idx >= 0 {
				return -1
			}
			idx = i
		}
	}
	return idx
}

// Only actual request rows may complete a previously missing direction.
// This runs before forecast-only carried rows are restored.
func (d *Day) completeInitiallyUnknownDirections(req Request) {
	if d == nil || d.State == nil || !req.Available {
		return
	}
	for _, t := range req.Trains {
		old, known := d.State.Meta[t.ID]
		if !known || validGateDirection(old.Direction) {
			continue
		}
		if corroboratedDirection(t, req.Epoch) || corroboratedScheduledDirection(old, t, req.Epoch) ||
			old.Code == t.Code && sameDirectionEndpoint(old.Origin, t.Origin) && sameDirectionEndpoint(old.Destination, t.Destination) && d.corroboratedOriginSchedule(t, req, true) {
			old.Direction = t.Direction
			d.State.Meta[t.ID] = old
		}
	}
}
