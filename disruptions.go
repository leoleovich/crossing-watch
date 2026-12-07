package main

import (
	"sort"
	"strings"
)

const releaseEstimate = int64(45)

// Ordinary services are grouped as an opposing pair only. A third service
// is a candidate only when an explicitly identified long-distance train is
// involved. These are historical/operator-observation based assumptions, not
// confirmed current barrier-controller rules. Never join cycles merely because
// their uncertainty envelopes overlap; retain each envelope independently.
func longDistance(t Train) bool {
	k := strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(t.Kind, " ", ""), "-", ""))
	return k == "intercity" || k == "enterprise" || k == "express"
}

func canJoin(w Window, tr Train, c Crossing) bool {
	if len(w.Trains) >= 3 || tr.ETA-c.Lead > w.End {
		return false
	}
	n, s, express := 0, 0, 0
	for _, t := range append(append([]Train(nil), w.Trains...), tr) {
		if t.Direction == "N" {
			n++
		} else if t.Direction == "S" {
			s++
		} else {
			return false
		}
		if longDistance(t) {
			express++
		}
	}
	if len(w.Trains) == 1 {
		return n == 1 && s == 1
	}
	return express > 0 && n > 0 && s > 0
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
	return w
}
