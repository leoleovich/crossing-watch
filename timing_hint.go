package main

import "math"

// Timing hints are separate from barrier windows. They are only last-known
// passage ranges for a train whose timing is unresolved, never an extension of
// the train's ETA or a statement about gate state.
type timingReference struct {
	eta    int64
	spread int64
}

func (s *Store) rememberTiming(pred map[string][]Train, conflicts map[string][]string, tracked map[string]*TrackedTrain, plans map[string][]ForecastStop, now int64) map[string][]TimingHint {
	next := make(map[string]map[string]timingReference, len(pred))
	out := make(map[string][]TimingHint)
	for crossing, trains := range pred {
		refs := make(map[string]timingReference, len(trains))
		for _, tr := range trains {
			if tr.ID != "" && tr.ETA > 0 && tr.ETA <= now+3600 && tr.ETA >= now-150 {
				refs[tr.ID] = timingReference{tr.ETA, min(max(tr.Uncertainty, 45), 150)}
			}
		}
		next[crossing] = refs
	}
	for crossing, ids := range conflicts {
		refs := next[crossing]
		if refs == nil {
			refs = make(map[string]timingReference)
			next[crossing] = refs
		}
		var c Crossing
		for _, candidate := range crossings {
			if candidate.ID == crossing {
				c = candidate
				break
			}
		}
		for _, id := range ids {
			hint := TimingHint{ID: id}
			tr := tracked[id]
			if tr != nil && tr.LastEvent > 0 && tr.LastEvent <= now &&
				now-tr.LastEvent <= 300 && tr.PositionKnown {
				hint.Station = tr.LastLocation
			}
			ref, ok := refs[id]
			if !ok && c.ID != "" && tr != nil {
				ref, ok = projectPendingTiming(plans[id], c.Km, tr.Direction, now)
			}
			if !ok {
				ref, ok = s.timingCache[crossing][id]
			}
			if ok {
				refs[id] = ref // Do not advance it with the wall clock.
				hint.Start, hint.End = ref.eta-ref.spread, ref.eta+ref.spread
			}
			out[crossing] = append(out[crossing], hint)
		}
	}
	s.timingCache = next // Prune resolved and untracked references.
	return out
}

// Use fresh published station points or confirmed movements for a marker even
// when the barrier model refuses to time the train. Never use scheduled-only
// gaps, a guessed departure, or a marker to synthesize a closure.
func projectPendingTiming(plan []ForecastStop, km float64, dir string, now int64) (timingReference, bool) {
	for i := 1; i < len(plan); i++ {
		a, b := plan[i-1], plan[i]
		ka, oka := stations[a.Code]
		kb, okb := stations[b.Code]
		if !oka || !okb || !((dir == "S" && ka < km && km < kb) || (dir == "N" && kb < km && km < ka)) {
			continue
		}
		depart, arrival := a.BaseD, b.BaseA
		if a.ActualD {
			depart = a.D
		}
		if b.ActualA {
			arrival = b.A
		}
		if !(a.ActualD || a.PublishedD) || !(b.ActualA || b.PublishedA) || !plausibleRun(arrival-depart, math.Abs(kb-ka)) {
			continue
		}
		eta := depart + int64(math.Round(float64(arrival-depart)*(km-ka)/(kb-ka)))
		if eta > now-150 && eta <= now+3600 {
			return timingReference{eta, 150}, true
		}
	}
	return timingReference{}, false
}
