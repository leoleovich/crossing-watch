package native

import (
	"math"
	"strings"
)

// Research: isolate the closure start from crossing passage and cycle membership.
func trySydneyDepartureStart(in GateInput, ws []GateWindow, forecastDeparture func(string) float64) {
	for i := range ws {
		w := &ws[i]
		if w.Unsupported || len(w.IDs) != 1 || w.Start >= in.Issue+300 || w.End <= in.Issue {
			continue
		}
		id := w.IDs[0]
		if in.Directions[id] != "S" || !strings.HasPrefix(id, "E") {
			continue
		}
		if i > 0 && w.Start-ws[i-1].End < 60 {
			continue
		}
		stamps := in.Stamps[id]
		if _, seen := VisiblePassage("S", "sydney", stamps); seen {
			continue
		}
		dep := stamps[Key{"SMONT", "D"}]
		if dep == 0 {
			dep = forecastDeparture(id)
		}
		passage := in.Forecasts[id][Key{"cx", "sydney"}]
		eta := passage[0]
		if dep == 0 || eta <= in.Issue || dep >= eta || w.End < eta {
			continue
		}
		start := math.Max(w.Start, math.Min(w.Start+90, math.Min(dep+10, eta-60)))
		if passage[1] > 0 {
			start = math.Max(w.Start, math.Min(start, passage[1]-10))
		}
		if start > 0 {
			w.Start = start
		}
	}
}

type sydneySeenCycle struct {
	start, end, passage int64
}

type sydneyPublished struct {
	at   int64
	byID map[string]sydneySeenCycle
}

// Veto a reopen only when this trial introduces it, never if stock made the correction.
func (s sydneyPublished) protect(epoch int64, offset int, stock, trial []GateWindow, cross map[string]map[Key]Estimate, held map[string]float64, crossing string) {
	if epoch <= s.at || epoch-s.at > 120 || len(stock) != len(trial) {
		return
	}
	now := float64(epoch) + float64(offset)
	for i, w := range trial {
		if len(w.IDs) != 1 || stock[i].Start > now || w.Start <= now || w.Start > now+120 {
			continue
		}
		id := w.IDs[0]
		prev, ok := s.byID[id]
		eta := cross[id][Key{"cx", crossing}][0]
		if v, ok := held[id]; ok {
			eta = v
		}
		if ok && prev.start <= s.at && prev.end > epoch && prev.passage > epoch && eta > now {
			trial[i] = stock[i]
		}
	}
}

func (s *sydneyPublished) remember(epoch int64, ws []Window) {
	s.at = epoch
	s.byID = make(map[string]sydneySeenCycle)
	for _, w := range ws {
		if w.Unavailable || len(w.Members) != 1 {
			continue
		}
		t := w.Members[0]
		s.byID[t.ID] = sydneySeenCycle{w.Start, w.End, t.ETA}
	}
}
