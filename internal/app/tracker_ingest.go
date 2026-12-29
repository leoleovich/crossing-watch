package app

import (
	"sort"
	"strconv"
	"strings"
)

func (t *Tracker) ingestBoards(rows []Row, now int64) {
	batch := orderedBoardGroups(rows, now)
	for _, group := range batch.groups {
		first := rows[group[0]]
		x := t.get(first.Code, first.Date, now)
		if x == nil {
			continue
		}
		for _, i := range group {
			r := rows[i]
			x.LastSeen = now
			x.LastBoard = now
			x.Board[r.Station] = r
			x.BoardSeen[r.Station] = now
			if r.Kind != "" {
				x.Kind = r.Kind
			}
			if r.Origin != "" {
				x.Origin = r.Origin
			}
			if r.Destination != "" {
				x.Destination = r.Destination
			}
			if v, e := strconv.ParseInt(r.Late, 10, 64); e == nil {
				x.Delay = v * 60
			}
		}
		if d := newestBoardDirection(rows, group, batch.sources); d != "" {
			x.Direction = d
		}
		if x.Direction == "" {
			x.Direction = side(x.Destination)
			if side(x.Origin) == x.Direction {
				x.Direction = ""
			}
		}
	}
}

// A successful board response is a new set, not an append-only log. Retain
// its old entries for route context but do not forecast from absent rows.
func (t *Tracker) reconcileBoards(rows []Row, successful []string, now int64) {
	ok := map[string]bool{}
	for _, k := range successful {
		ok[k] = true
	}
	present := map[string]map[string]bool{}
	for _, r := range rows {
		id := trainID(r.Code, r.Date, now)
		if present[id] == nil {
			present[id] = map[string]bool{}
		}
		present[id][r.Station] = true
	}
	for id, x := range t.Trains {
		for k := range x.Board {
			if ok[k] && !present[id][k] && now-x.BoardSeen[k] <= boardFresh {
				x.BoardSeen[k] = now - boardFresh - 1
			}
		}
	}
	t.ingestBoards(rows, now)
}

func (x *TrackedTrain) ordered() []Stop {
	out := make([]Stop, 0, len(x.Stops))
	for _, s := range x.Stops {
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Order != out[j].Order {
			return out[i].Order < out[j].Order
		}
		if x.Direction == "N" {
			return stations[out[i].Code] > stations[out[j].Code]
		}
		return stations[out[i].Code] < stations[out[j].Code]
	})
	return out
}
func (x *TrackedTrain) latest() (Stop, bool) {
	var last Stop
	var stamp int64
	for _, s := range x.ordered() {
		e := max(s.Arrival, s.Departure)
		if e > stamp || e != 0 && e == stamp && s.Order > last.Order {
			last = s
			stamp = e
		}
	}
	return last, stamp > 0
}
func (t *Tracker) ingestDetail(x *TrackedTrain, stops []Stop, now int64) {
	x.LastDetail = now
	x.DetailEmpty = len(stops) == 0
	if len(stops) == 0 {
		return
	}
	for _, s := range stops {
		old := x.Stops[s.Code]
		if s.Arrival == 0 {
			s.Arrival = old.Arrival
		}
		if s.Departure == 0 {
			s.Departure = old.Departure
		}
		// Missing expectations are not renewed by a successful fetch. Only
		// confirmed movement events persist across missing fields.
		s.Updated = now
		x.Stops[s.Code] = s
	}
	ss := x.ordered()
	if len(ss) > 1 {
		delta := stations[ss[len(ss)-1].Code] - stations[ss[0].Code]
		if delta > 0 {
			x.Direction = "S"
		} else if delta < 0 {
			x.Direction = "N"
		}
	}
	for i, s := range ss {
		for _, e := range []struct {
			k      string
			actual int64
		}{{s.Code + "/A", s.Arrival}, {s.Code + "/D", s.Departure}} {
			if e.actual == 0 || x.Validated[e.k] {
				continue
			}
			t.score(x.Pending[e.k], e.actual)
			x.Validated[e.k] = true
			delete(x.Pending, e.k)
		}
		if s.Arrival > 0 && s.Departure > s.Arrival && !x.Learned[s.Code+"/dwell"] {
			// Origin/destination layovers are not station dwells.
			if kind := strings.ToUpper(strings.TrimSpace(s.Kind)); kind != "O" && kind != "D" && kind != "DESTINATION" {
				addSample(t.Dwells, dwellKey(x.Direction, s.Code, kind), s.Departure-s.Arrival)
			}
			x.Learned[s.Code+"/dwell"] = true
		}
		if i > 0 {
			p := ss[i-1]
			k := p.Code + "/" + s.Code
			if p.Departure > 0 && s.Arrival > p.Departure && !x.Learned[k] {
				addSample(t.Runs, k, s.Arrival-p.Departure)
				x.Learned[k] = true
			}
		}
	}
}
func addSample(m map[string]*sampleSet, k string, v int64) {
	if m[k] == nil {
		m[k] = &sampleSet{}
	}
	m[k].add(v)
}
func abs64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}
