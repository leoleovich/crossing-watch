package native

import (
	"math"
	"sort"
	"strings"
)

// Before departure the actual trajectory cannot prove direction. Require the
// current service to be explicitly not running, no actual movement in the
// current or retained record, a documented origin and ordered route, and
// future origin departure with two downstream boards consistent with the
// same timetable. This restores identity only, never creates a departure.
func (d *Day) corroboratedScheduledDirection(t Train, req Request) bool {
	return d.corroboratedOriginSchedule(t, req, false)
}

// An initially unclassified service can have a restored explicit direction
// on the station boards before it appears in the current-trains feed. The
// board-only path requires the very same documented origin and route proof.
func (d *Day) corroboratedOriginSchedule(t Train, req Request, allowBoardOnly bool) bool {
	issue := req.Epoch
	boardOnly := allowBoardOnly && t.CurrentStatus == "" && t.LastCurrent == 0 && t.ReportedLat == 0 && t.ReportedLon == 0
	currentN := t.CurrentStatus == "N" && t.LastCurrent > 0 && t.LastCurrent <= issue && issue-t.LastCurrent <= 90
	if !validGateDirection(t.Direction) || (!currentN && !boardOnly) || t.MovementEmpty ||
		t.LastDetail <= 0 || t.LastDetail > issue || issue-t.LastDetail > 120 {
		return false
	}
	for _, s := range t.Stops {
		if s.Arrival != 0 || s.Departure != 0 {
			return false
		}
	}
	for _, events := range d.State.Stamps[t.ID] {
		if len(events) > 0 {
			return false
		}
	}
	sign := 1.0
	if t.Direction == "N" {
		sign = -1
	}
	scheduled, ok := documentedDirectionSchedule(t.Stops, sign)
	if !ok {
		return false
	}
	origin := scheduled[0]
	if origin.kind != "O" || origin.d <= issue || origin.d > issue+1800 {
		return false
	}
	if named, known := d.names[t.Origin]; known && named != origin.code {
		return false
	}
	route := map[string]scheduledDirectionMark{}
	for _, s := range scheduled {
		if _, duplicate := route[s.code]; duplicate {
			return false
		}
		route[s.code] = s
	}
	seen := map[string]bool{}
	var boards []directionBoardMark
	shift := int64(0)
	originSeen := false
	for _, b := range t.Boards {
		s, known := route[b.Station]
		if !known || !(freshDirectionBoard(req, b) || boardOnly && freshSameSecondOriginBoard(req, b)) {
			continue
		}
		// A fresh departure/location report contradicts the scheduled phase.
		if strings.TrimSpace(b.LastLocation) != "" || seen[b.Station] {
			return false
		}
		seen[b.Station] = true
		if b.Station == origin.code {
			if b.ExpectedDeparture <= issue || math.Abs(float64(b.ExpectedDeparture-origin.d)) > 120 {
				return false
			}
			shift = b.ExpectedDeparture - origin.d
			originSeen = true
		} else if b.ExpectedArrival > issue && b.ExpectedArrival <= issue+2100 {
			boards = append(boards, directionBoardMark{s.km, b.ExpectedArrival})
		}
	}
	if !originSeen || len(boards) < 2 {
		return false
	}
	sort.Slice(boards, func(i, j int) bool { return boards[i].km*sign < boards[j].km*sign })
	prev := directionBoardMark{origin.km, origin.d + shift}
	for _, b := range boards {
		var when int64
		for _, s := range scheduled {
			if s.km == b.km {
				when = s.a
				break
			}
		}
		distance := (b.km - prev.km) * sign
		if when <= 0 || math.Abs(float64(b.at-when-shift)) > 120 || distance <= 0 || float64(b.at-prev.at) < math.Max(10, distance*1000/35) {
			return false
		}
		prev = b
	}
	for _, cx := range CX {
		if (cx-origin.km)*sign > 0 && (prev.km-cx)*sign > 0 {
			return true
		}
	}
	return false
}

// The source includes milliseconds while receipt and issue clocks are
// integer seconds. The source must still be in the recorded receipt second
// (never a later second) and the original age bound remains in force.
func freshSameSecondOriginBoard(req Request, b Board) bool {
	wall := float64(req.Epoch + int64(req.UTCOffset))
	received := float64(b.Seen + int64(req.UTCOffset))
	source := boardSourceClock(b.SourceTime)
	return b.Seen > 0 && received <= wall && source > received && math.Floor(source) == received && wall-received <= 90
}
