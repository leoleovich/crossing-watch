package main

import (
	"sort"
	"strings"
)

const (
	releaseEstimate   = int64(45)
	reopeningEstimate = int64(20)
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

// The opposing-train estimate assumes 5 seconds to raise and 10 to
// lower, plus 20 fully open. Other pairs retain their more conservative
// allowances. This is a forecast parameter, not a measured controller rule.
func passageReserves(prev, next Train) (raise, lower int64) {
	if opposite(prev, next) {
		return opposingRaise, opposingLower
	}
	return raisingReserve, loweringReserve
}

func canFitReopening(prev, next Train) bool {
	raise, lower := passageReserves(prev, next)
	return next.ETA-prev.ETA >= raise+reopeningEstimate+lower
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
		prev.End = max(last.ETA+raise, min(prev.End, first.ETA-lower-reopeningEstimate))
		next.Start = prev.End + reopeningEstimate
		next.EstimatedBreakBefore = reopeningEstimate
	}
}

func disruptions(c Crossing, trains []Train, now int64) []Window {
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
		if len(w) > 0 && canJoin(w[len(w)-1], tr, c) {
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
