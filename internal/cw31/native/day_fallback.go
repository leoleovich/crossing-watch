package native

import (
	"math"
)

// originDue: the train should already have left its origin.
func (d *Day) originDue(id string, seq []string, n float64) bool {
	s := d.sched(id, seq[0])
	dep := firstNonzero(s[1], s[0])
	return dep != 0 && dep < n
}

// boardsReportOutside: another same-direction train of the same kind had a board-reported
// position outside the corridor in the last hour, so boards are reporting such trains
// before they reach the corridor.
func (d *Day) boardsReportOutside(id, dn string, n float64) bool {
	kind := trainKind(serviceCode(id))
	for other, ev := range d.same.ev {
		if other == id || d.State.Meta[other].Direction != dn || trainKind(serviceCode(other)) != kind {
			continue
		}
		for k, stamps := range ev {
			if _, onCorridor := ST[k.Code]; onCorridor {
				continue
			}
			for _, s := range stamps {
				if s.At <= n && s.At > n-entryLatenessWindow {
					return true
				}
			}
		}
	}
	return false
}

// Feed-wide position loss (see Ingest): at least this many running trains, fewer than this share placed.
const (
	positionLossMinTrains = 5
	positionLossShare     = 0.4
)

// boardExpectedEntry is the boards' own expected time at the first corridor station of the route,
// for a train that no board or coordinate places. Rows the boards listed within boardRecentAge
// count: in the Dec 8–11 captures, 12% of rows dropped off a board more than two minutes before the
// train left that station, so a train missing from a board for a few minutes may still be due
// there. A route starting in the corridor keeps its timetable departure, and an expected time more
// than an hour from the timetable is not used. A time already past (the train is overdue there) is
// taken as now.
func (d *Day) boardExpectedEntry(n float64, id string, seq []string) (Key, float64, bool) {
	rows := d.issueBoards[id]
	if len(rows) == 0 || len(seq) == 0 {
		return Key{}, 0, false
	}
	if _, onCorridor := ST[seq[0]]; onCorridor {
		return Key{}, 0, false
	}
	for _, c := range seq[1:] {
		if _, onCorridor := ST[c]; !onCorridor {
			continue
		}
		var best Board
		found := false
		for _, r := range rows {
			if r.Station == c && (r.ExpectedArrival != 0 || r.ExpectedDeparture != 0) && (!found || r.Seen > best.Seen) {
				best, found = r, true
			}
		}
		if !found {
			continue
		}
		k, at := Key{Code: c, Event: "A"}, best.ExpectedArrival
		if at == 0 {
			k, at = Key{Code: c, Event: "D"}, best.ExpectedDeparture
		}
		t := float64(at + d.boardOffset)
		s := d.sched(id, c)
		ref := firstNonzero(s[0], s[1])
		if k.Event == "D" {
			ref = firstNonzero(s[1], s[0])
		}
		if ref == 0 || math.Abs(t-ref) > 3600 {
			return Key{}, 0, false
		}
		return k, math.Max(t, n), true
	}
	return Key{}, 0, false
}
