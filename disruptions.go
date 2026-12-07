package main

import "sort"

const (
	releaseEstimate   = int64(45)
	reopeningEstimate = int64(20)
)

// One train in each direction may share a cycle. ETA order is fixed before
// predicting gate timing; directional pairing is a model assumption.
func canJoin(w Window, tr Train, c Crossing) bool {
	if len(w.Trains) != 1 || tr.ETA-c.Lead > w.End {
		return false
	}
	prev := w.Trains[0].Direction
	return prev == "N" && tr.Direction == "S" || prev == "S" && tr.Direction == "N"
}

// Fit the nominal reopening between adjacent cycles without moving train ETAs
// or narrowing their risk envelopes. Prefer the previous train's nominal
// release, bounded by the published crossing forecasts. If even a 20-second
// gap cannot fit between the two passages, leave the timing unresolved.
func fitReopenings(ws []Window) {
	for i := 1; i < len(ws); i++ {
		prev, next := &ws[i-1], &ws[i]
		gap := next.Start - prev.End
		if gap >= reopeningEstimate {
			if gap == reopeningEstimate {
				next.EstimatedBreakBefore = reopeningEstimate
			}
			continue
		}
		last := prev.Trains[len(prev.Trains)-1].ETA
		first := next.Trains[0].ETA
		if first-last < reopeningEstimate+2 {
			// Keep this unresolved window from extending backwards across
			// a break already fitted before the previous cycle.
			next.Start = max(next.Start, prev.Start)
			continue
		}
		prev.End = min(prev.End, first-reopeningEstimate-1)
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
