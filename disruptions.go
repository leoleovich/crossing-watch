package main

import (
	"sort"
	"strings"
)

const (
	releaseEstimate   = int64(45)
	reopeningEstimate = int64(20)
	minimumPassageGap = int64(60)       // no modeled reopening below this headway
	minimumStandalone = releaseEstimate // forecast guard, not a physical minimum
	raisingReserve    = int64(8)
	loweringReserve   = int64(26)
	opposingRaise     = int64(5)
	opposingLower     = int64(10)
)

func opposite(a, b Train) bool {
	return a.Direction == "N" && b.Direction == "S" || a.Direction == "S" && b.Direction == "N"
}

func expressThenDART(lead, follow Train) bool {
	return lead.PassThrough && !strings.EqualFold(lead.Kind, "DART") && strings.EqualFold(follow.Kind, "DART") &&
		(lead.Direction == "N" || lead.Direction == "S") && lead.Direction == follow.Direction &&
		follow.ETA > lead.ETA && follow.ETA-lead.ETA < releaseEstimate+reopeningEstimate+loweringReserve
}

// Default to an opposing pair. An observed non-stopping express closely
// followed by a DART can form a same-direction pair, or add one train to a
// cycle that also contains an opposing service. Never extend beyond three.
func canJoin(w Window, tr Train, c Crossing) bool {
	if len(w.Trains) == 0 || len(w.Trains) >= 3 || tr.ETA-c.Lead > w.End {
		return false
	}
	prev := w.Trains[len(w.Trains)-1]
	if len(w.Trains) == 1 {
		return (opposite(prev, tr) && !canFitReopening(prev, tr)) || expressThenDART(prev, tr)
	}
	first := w.Trains[0]
	if expressThenDART(prev, tr) && opposite(first, prev) {
		return true
	}
	return expressThenDART(first, prev) && opposite(prev, tr) && !canFitReopening(prev, tr)
}

// Preserve the cycle reserves when fitting gaps, and require at least
// 60 seconds between estimated passages before considering a reopening.
// These are forecast parameters, not measured controller rules.
func passageReserves(prev, next Train) (raise, lower int64) {
	if opposite(prev, next) {
		return opposingRaise, opposingLower
	}
	return raisingReserve, loweringReserve
}

func canFitReopening(prev, next Train) bool {
	raise, lower := passageReserves(prev, next)
	return next.ETA-prev.ETA >= max(minimumPassageGap, raise+reopeningEstimate+lower)
}

// Fit a nominal reopening without moving train ETAs or narrowing their risk
// envelopes. These reserves do not establish the physical gate state.
func fitReopenings(ws []Window) {
	for i := 1; i < len(ws); i++ {
		prev, next := &ws[i-1], &ws[i]
		last := prev.Trains[len(prev.Trains)-1]
		first := next.Trains[0]
		if !canFitReopening(last, first) {
			// Suppress even a natural nominal gap; these cycles cannot support
			// a reopening estimate. Don't cover a break before the prior cycle.
			next.Start = min(max(next.Start, prev.Start), prev.End)
			next.RiskStart = min(next.RiskStart, next.Start)
			continue
		}
		raise, lower := passageReserves(last, first)
		next.Start = min(next.Start, first.ETA-lower)
		next.RiskStart = min(next.RiskStart, next.Start)
		gap := next.Start - prev.End
		if gap >= reopeningEstimate {
			if gap == reopeningEstimate {
				next.EstimatedBreakBefore = reopeningEstimate
			}
			continue
		}
		prevEnd := max(last.ETA+raise, min(prev.End, first.ETA-lower-reopeningEstimate))
		nextStart := prevEnd + reopeningEstimate
		if prevEnd-prev.Start < minimumStandalone || next.End-nextStart < minimumStandalone {
			// Don't manufacture two short openings by squeezing an
			// entire middle closure into an implausibly short sliver.
			// Preserve the separate train forecasts without promising a gap.
			next.Start = min(max(next.Start, prev.Start), prev.End)
			next.RiskStart = min(next.RiskStart, next.Start)
			continue
		}
		prev.End = prevEnd
		next.Start = nextStart
		next.EstimatedBreakBefore = reopeningEstimate
	}
}

const pairRecheckSeconds = releaseEstimate + reopeningEstimate + opposingLower

type trainPair [2]string

func pairID(a, b Train) trainPair {
	if a.ID > b.ID {
		return trainPair{b.ID, a.ID}
	}
	return trainPair{a.ID, b.ID}
}

// A running two-train estimate should not flip to a short road opening just
// because one provisional train time moved. Keep the two known IDs together
// only while their forecast windows still overlap and evidence is incomplete.
func disruptionContinuity(c Crossing, current []Train, previous []Window, conflicts []string, tracked map[string]*TrackedTrain, now int64) []Window {
	pending := make(map[string]bool, len(conflicts))
	for _, id := range conflicts {
		pending[id] = true
	}
	known := make(map[string]Train, len(current))
	for _, tr := range current {
		known[tr.ID] = tr
	}
	keep := map[trainPair]bool{}
	for _, w := range previous {
		if len(w.Trains) != 2 || w.Start > now || now > w.End+30 {
			continue
		}
		first, second := w.Trains[0], w.Trains[1]
		if first.ID == "" || second.ID == "" || !opposite(first, second) || !(pending[first.ID] || pending[second.ID]) {
			continue
		}
		keep[pairID(first, second)] = true

		// If only the second ETA vanished while the train is reported at an
		// immediately upstream platform, carry its existing ETA briefly.
		// Don't slide it forward, extrapolate from a distant station, or keep
		// a train the tracker no longer considers relevant to this crossing.
		lead, leadPresent := known[first.ID]
		_, secondPresent := known[second.ID]
		if !leadPresent || secondPresent || !pending[second.ID] ||
			second.ETA < now-30 || second.ETA > now+pairRecheckSeconds ||
			!opposite(lead, second) || second.ETA <= lead.ETA || second.ETA-lead.ETA > pairRecheckSeconds ||
			lead.ETA+releaseEstimate+max(0, lead.Uncertainty) <= now ||
			!reportedAtApproach(tracked[second.ID], c, now) {
			continue
		}
		between := false
		for _, other := range current {
			if other.ID != lead.ID && other.ETA >= lead.ETA && other.ETA <= second.ETA {
				between = true
				break
			}
		}
		if between {
			continue
		}
		second.Basis = "Last approach estimate · train reported at adjacent station"
		second.Uncertainty = max(150, second.Uncertainty)
		current = append(append([]Train(nil), current...), second)
		known[second.ID] = second
	}
	return disruptionsWithPairs(c, current, now, keep)
}

func reportedAtApproach(x *TrackedTrain, c Crossing, now int64) bool {
	if x == nil || !x.PositionKnown || x.LastEvent <= 0 || now-x.LastEvent > 150 || x.LastEvent > now {
		return false
	}
	stop, ok := x.latest()
	km, onRoute := stations[stop.Code]
	if !ok || !onRoute || stop.Arrival <= 0 || stop.Departure > 0 || stop.Kind == "D" || stop.Kind == "DESTINATION" {
		return false
	}
	gap := c.Km - km
	return x.Direction == "S" && gap > 0 && gap <= .2 || x.Direction == "N" && gap < 0 && gap >= -.2
}

func disruptions(c Crossing, trains []Train, now int64) []Window {
	return disruptionsWithPairs(c, trains, now, nil)
}

func disruptionsWithPairs(c Crossing, trains []Train, now int64, keep map[trainPair]bool) []Window {
	// Stable chronological order, including when the input came from a map.
	ts := append([]Train(nil), trains...)
	sort.Slice(ts, func(i, j int) bool {
		if ts[i].ETA != ts[j].ETA {
			return ts[i].ETA < ts[j].ETA
		}
		return ts[i].ID < ts[j].ID
	})
	w := []Window{}
	seen := map[string]bool{}
	for _, tr := range ts {
		if tr.ETA <= 0 {
			continue
		}
		u := max(0, tr.Uncertainty)
		start, end := tr.ETA-c.Lead, tr.ETA+releaseEstimate
		riskStart, riskEnd := start-u, end+u
		if riskEnd <= now || riskStart > now+3600 {
			continue
		}
		if tr.ID != "" {
			if seen[tr.ID] {
				continue
			}
			seen[tr.ID] = true
		}
		keepActive := false
		if len(w) > 0 && len(w[len(w)-1].Trains) == 1 {
			prev := w[len(w)-1]
			first := prev.Trains[0]
			keepActive = keep[pairID(first, tr)] && opposite(first, tr) &&
				tr.ETA-first.ETA <= pairRecheckSeconds && start <= prev.End
		}
		if len(w) > 0 && (canJoin(w[len(w)-1], tr, c) || keepActive) {
			last := &w[len(w)-1]
			last.End = max(last.End, end)
			last.RiskStart = min(last.RiskStart, riskStart)
			last.RiskEnd = max(last.RiskEnd, riskEnd)
			last.Trains = append(last.Trains, tr)
			last.NominalCount = len(last.Trains)
		} else {
			w = append(w, Window{Start: start, End: end, RiskStart: riskStart, RiskEnd: riskEnd, Trains: []Train{tr}, NominalCount: 1})
		}
	}
	fitReopenings(w)
	return w
}
