package native

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

// Ingest preserves the queue's order of issue availability and remembers only
// revisions that could actually have been seen at the current poll.
func (d *Day) Ingest(n float64, trains []Train, routes map[string][]Stop, utcOffset int64) error {
	s := d.State
	if len(s.Boards) != 0 && n <= s.Boards[len(s.Boards)-1].At {
		return fmt.Errorf("non-increasing issue clock")
	}
	wall := func(t int64) float64 {
		if t == 0 {
			return 0
		}
		return float64(t + utcOffset)
	}
	tt := append([]Train(nil), trains...)
	sort.SliceStable(tt, func(i, j int) bool { return tt[i].ID < tt[j].ID })
	s.Current = make(map[string]TrainState, len(tt))
	d.originBoards = make(map[string][]Board)
	d.issueBoards = make(map[string][]Board)
	var running, noCoordinates, listed, placed int
	d.boardOffset = utcOffset
	nextPositionTrack := make(map[string]boardCoordinateTrack)
	b := BoardIssue{At: n, IDs: make([]string, 0, len(tt)), Rows: make(map[string]boardEvidence, len(tt))}
	for _, t := range tt {
		t = d.quarantineContradictedMovement(t, n, utcOffset)
		id := t.ID
		if _, ok := s.Current[id]; !ok {
			b.IDs = append(b.IDs, id)
		}
		if _, ok := s.Meta[id]; !ok {
			s.Meta[id] = TrainMeta{t.Code, t.Direction, t.Kind, t.Origin, t.Destination}
		}
		s.Current[id] = TrainState{Status: t.CurrentStatus, Lat: t.ReportedLat, LastDetail: wall(t.LastDetail), MovementEmpty: t.MovementEmpty}
		evidence := compactBoards(t.Boards)
		if track, ok := trackBoardCoordinate(t, wall(t.LastCurrent), n, s.PositionTrack[id]); ok {
			nextPositionTrack[id] = track
			phase, name, _ := strings.Cut(evidence.LatestLocation.LastLocation, " ")
			if phase == "Departed" && d.names[name] == track.Station && track.First > 0 && track.Before > 0 {
				evidence.PositionFirst = track.First
				evidence.PositionBefore = track.Before
				evidence.PositionDirection = track.Direction
			}
		}
		b.Rows[id] = evidence
		var recent []Board
		listedNow, placedNow := false, false
		for _, row := range t.Boards {
			age := d.boardRowAge(row, n)
			if age < 0 || age > boardRecentAge {
				continue
			}
			recent = append(recent, row)
			if age <= boardCurrentAge {
				listedNow = true
				placedNow = placedNow || row.LastLocation != ""
			}
		}
		if len(recent) > 0 {
			d.issueBoards[id] = recent
		}
		if t.CurrentStatus == "R" {
			running++
			if t.ReportedLat == 0 {
				noCoordinates++
			}
			if listedNow {
				listed++
				if placedNow {
					placed++
				}
			}
		}
		if len(t.Boards) > 0 && t.CurrentStatus == "" && t.State == "scheduled" && trainKind(t.Code) == "DART" {
			d.originBoards[id] = t.Boards
		}
		sched := s.Schedule[id]
		kinds := s.KindOrder[id]
		for _, stop := range t.Stops {
			c := stop.Code
			if !containsString(kinds, c) {
				kinds = append(kinds, c)
			}
			sa, sd := wall(stop.ScheduledA), wall(stop.ScheduledD)
			if sa != 0 || sd != 0 {
				if sched == nil {
					sched = make(map[string][2]float64)
				}
				sched[c] = [2]float64{firstNonzero(sa, sd), firstNonzero(sd, sa)}
			}
			for i, v := range [2]float64{wall(stop.Arrival), wall(stop.Departure)} {
				if v == 0 || v > n+5 {
					continue
				}
				target := Key{Code: c, Event: [2]string{"A", "D"}[i]}
				stamps := s.Stamps[id]
				if stamps == nil {
					stamps = make(map[Key][]Stamp)
					s.Stamps[id] = stamps
					s.StampIDs = append(s.StampIDs, id)
				}
				history := stamps[target]
				dupe := false
				for _, prev := range history {
					if prev.Time == v {
						dupe = true
						break
					}
				}
				if !dupe {
					stamps[target] = append(history, Stamp{n, v})
				}
			}
		}
		s.KindOrder[id] = kinds
		if sched != nil {
			s.Schedule[id] = sched
		}
		if route := routes[id]; len(route) != 0 {
			route = append([]Stop(nil), route...)
			sort.SliceStable(route, func(i, j int) bool {
				if route[i].Order == route[j].Order {
					return route[i].Code < route[j].Code
				}
				return route[i].Order < route[j].Order
			})
			r := Route{Seq: make([]string, 0, len(route)), Schedule: make(map[string][2]float64, len(route))}
			for _, stop := range route {
				c := stop.Code
				if _, ok := r.Schedule[c]; !ok {
					r.Seq = append(r.Seq, c)
				}
				r.Schedule[c] = [2]float64{nonzeroSub(wall(stop.ScheduledA), d.Zero), nonzeroSub(wall(stop.ScheduledD), d.Zero)}
			}
			// Live route schedules are evidence for this exact dated service,
			// not a replacement for another service or the historical template.
			d.Routes[id] = r
		}
	}
	// Feed-wide losses, not one odd train. Position loss: the boards list running trains but give
	// fewer than two in five a position. Only rows listed now count (boardCurrentAge): a train keeps
	// its older rows, with the positions they had, after they drop off the boards. Coordinate loss:
	// fewer than two in five running trains report coordinates.
	// Across the Dec 8–14 captures no poll came close (at most 22% without current board text).
	d.positionLoss = listed >= positionLossMinTrains && float64(placed) < positionLossShare*float64(listed)
	d.coordinateLoss = running >= positionLossMinTrains && float64(running-noCoordinates) < positionLossShare*float64(running)
	s.ActiveIDs = b.IDs
	s.PositionTrack = nextPositionTrack
	s.Boards = append(s.Boards, b)
	d.same = nil
	return nil
}

// Board timestamps are the same Dublin wall-clock scale as Day's issue time.
func boardSourceClock(value string) float64 {
	if len(value) < 19 {
		return 0
	}
	at, err := time.Parse("2006-01-02T15:04:05", value[:19])
	if err != nil {
		return 0
	}
	return float64(at.Unix())
}

func compactBoards(rows []Board) boardEvidence {
	e := boardEvidence{}
	for _, row := range rows {
		src := boardSourceClock(row.SourceTime)
		if src == 0 {
			continue
		}
		if e.Latest == 0 || src > e.Latest {
			e.Latest = src
		}
		if row.LastLocation != "" && (e.LatestLocation.SourceTime == 0 || src > e.LatestLocation.SourceTime) {
			e.LatestLocation = BoardObservation{SourceTime: src, LastLocation: row.LastLocation}
		}
	}
	return e
}

func containsString(seq []string, v string) bool {
	for _, c := range seq {
		if c == v {
			return true
		}
	}
	return false
}

func (d *Day) seqOf(id string) []string {
	if r, _, ok := d.routeFor(id); ok {
		return r.Seq
	}
	seq := append([]string(nil), d.State.KindOrder[id]...)
	north := d.State.Meta[id].Direction == "N"
	sort.SliceStable(seq, func(i, j int) bool {
		if north {
			return ST[seq[i]] > ST[seq[j]]
		}
		return ST[seq[i]] < ST[seq[j]]
	})
	return seq
}

func eventPosition(seq []string, key Key) int {
	for i, c := range seq {
		if c == key.Code {
			r := 2 * i
			if key.Event == "D" {
				r++
			}
			return r
		}
	}
	return -1
}

func (d *Day) schedStep(id string, seq []string, p0, p1 int) float64 {
	r, _, ok := d.routeFor(id)
	if !ok {
		return 180
	}
	getTime := func(p int) float64 {
		ad := r.Schedule[seq[p/2]]
		return firstNonzero(ad[p%2], ad[1-p%2])
	}
	a, b := getTime(p0), getTime(p1)
	if a == 0 || b == 0 {
		return 180
	}
	return math.Max(30, b-a)
}
