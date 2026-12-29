package app

import (
	"cmp"
	"slices"
	"strconv"
	"time"
)

// Station requests complete concurrently. Per-service metadata must follow
// provider timestamps, not goroutine completion order. Group only within the
// existing service admission order and keep all station-level evidence.
type boardBatch struct {
	groups  [][]int
	sources []time.Time
}

func orderedBoardGroups(rows []Row, now int64) boardBatch {
	byID := map[string]int{}
	clockCache := map[string]time.Time{}
	batch := boardBatch{sources: make([]time.Time, len(rows))}
	for j, r := range rows {
		if _, ok := stations[r.Station]; !ok || r.Code == "" || (r.A > now+3600 && r.D > now+3600) {
			continue
		}
		id := trainID(r.Code, r.Date, now)
		i, ok := byID[id]
		if !ok {
			i = len(batch.groups)
			byID[id] = i
			batch.groups = append(batch.groups, nil)
		}
		at, ok := clockCache[r.ServerTime]
		if !ok {
			at = boardSourceTime(r.ServerTime)
			clockCache[r.ServerTime] = at
		}
		batch.sources[j] = at
		batch.groups[i] = append(batch.groups[i], j)
	}
	for _, g := range batch.groups {
		slices.SortFunc(g, func(i, j int) int {
			a, b := rows[i], rows[j]
			if c := batch.sources[i].Compare(batch.sources[j]); c != 0 {
				return c
			}
			// If two rows describe the same station at the same clock, prefer
			// explicit estimates over inferred fallback clocks. Other ties use
			// canonical fields so response completion order is irrelevant.
			return cmp.Or(cmp.Compare(a.Station, b.Station),
				cmp.Compare(boardRowQuality(a), boardRowQuality(b)), cmp.Compare(a.Code, b.Code), cmp.Compare(a.Date, b.Date),
				cmp.Compare(a.Direction, b.Direction), cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.Origin, b.Origin), cmp.Compare(a.Destination, b.Destination),
				cmp.Compare(a.A, b.A), cmp.Compare(a.D, b.D), cmp.Compare(a.Arrival, b.Arrival), cmp.Compare(a.Departure, b.Departure),
				cmp.Compare(a.ServerTime, b.ServerTime), cmp.Compare(a.Due, b.Due), cmp.Compare(a.Status, b.Status), cmp.Compare(a.Location, b.Location),
				cmp.Compare(a.LastLocation, b.LastLocation), cmp.Compare(a.Late, b.Late), cmp.Compare(strconv.FormatBool(a.FallbackA), strconv.FormatBool(b.FallbackA)), cmp.Compare(strconv.FormatBool(a.FallbackD), strconv.FormatBool(b.FallbackD)))
		})
	}
	return batch
}
func boardRowQuality(r Row) int {
	n := 0
	if !r.FallbackA {
		n++
	}
	if !r.FallbackD {
		n++
	}
	return n
}

// An equally fresh contradictory direction is not new directional evidence.
// Keep a known direction (or use consistent endpoint metadata if unknown).
func newestBoardDirection(rows []Row, group []int, sources []time.Time) string {
	var chosen string
	var conflict bool
	var latest time.Time
	for _, i := range group {
		d := direction(rows[i].Direction)
		if d == "" {
			continue
		}
		at := sources[i]
		if chosen == "" || at.After(latest) {
			chosen, latest, conflict = d, at, false
			continue
		}
		if at.Equal(latest) && d != chosen {
			conflict = true
		}
	}
	if conflict {
		return ""
	}
	return chosen
}
