package app

import (
	"math"
	"sort"
	"strings"
)

func (t *Tracker) predictions(now int64) (map[string][]Train, TrackerStats) {
	ps := []*Plan{}
	st := t.Stats
	st.Tracked = len(t.Trains)
	st.Held = 0
	st.Stale = 0
	st.MovementFresh = 0
	st.MovementNeeded = 0
	st.CongestionAdjusted = 0
	st.LearnedSegments = len(t.Runs)
	for _, x := range t.Trains {
		x.updateState(now)
		if x.State == "departure overdue" {
			// Overdue against a ~0 s published dwell is normal; only a dwell
			// beyond the learned p90 plus reporting lag is a hold.
			if last, ok := x.latest(); ok && last.Departure == 0 && t.normalDwellInProgress(x, last.Code, last.Arrival, now) {
				x.State = "at station"
			}
		}
		if x.State == "departure overdue" {
			st.Held++
		}
		if x.State == "stale" {
			st.Stale++
		}
		if x.needsDetails(now) {
			st.MovementNeeded++
			if x.LastDetail > 0 && now-x.LastDetail <= detailFresh && !x.DetailEmpty {
				st.MovementFresh++
			}
		}
		if x.State == "stale" {
			continue
		}
		ps = append(ps, t.plan(x, now))
	}
	// Repair confirmed anchors before checking dependent legs against leaders.
	for _, p := range ps {
		t.chainAnchor(p, now)
	}
	for _, p := range ps {
		t.chainForward(p, ps, now)
	}
	t.constrain(ps)
	st.FollowGraphLinked = t.followGraph(ps, now)
	t.projectOrder(ps, now)
	t.LastPlans = make(map[string][]ForecastStop, len(ps))
	for _, p := range ps {
		t.LastPlans[p.X.ID] = append([]ForecastStop(nil), p.Stops...)
	}
	out := map[string][]Train{}
	t.CrossingConflicts = map[string][]string{}
	staleConflict := map[string]bool{}
	for _, c := range crossings {
		out[c.ID] = []Train{}
	}
	for _, x := range t.Trains {
		if x.State != "stale" {
			continue
		}
		reported, ok := corroboratedBoardStation(x, now)
		for _, c := range crossings {
			if staleAffects(x, c) && !(ok && beyondCrossing(x.Direction, stations[reported], c)) {
				staleConflict[c.ID] = true
				t.CrossingConflicts[c.ID] = append(t.CrossingConflicts[c.ID], x.ID)
			}
		}
	}
	for _, p := range ps {
		x := p.X
		if p.Adjusted {
			st.CongestionAdjusted++
		}
		for _, s := range p.Stops {
			for _, e := range []struct {
				k                 string
				a, b              int64
				actual, published bool
			}{{s.Code + "/A", s.A, s.BaseA, s.ActualA, s.PublishedA}, {s.Code + "/D", s.D, s.BaseD, s.ActualD, s.PublishedD}} {
				if !p.Unresolved && !e.actual && e.published && !x.Validated[e.k] && e.a > 0 && e.b > 0 && max(e.a, e.b) >= now-600 && min(e.a, e.b) <= now+1800 {
					x.Pending[e.k] = recordPrediction(x.Pending[e.k], PredictionSample{now, e.a, e.b})
				}
			}
		}
		reported, reportedOK := reportedBoardStation(x, now)
		recentStation, recentOK := corroboratedBoardStation(x, now)
		for _, c := range crossings {
			downstream := recentOK && beyondCrossing(x.Direction, stations[recentStation], c)
			bracket := false
			for i := 1; i < len(p.Stops); i++ {
				ka, kb := stations[p.Stops[i-1].Code], stations[p.Stops[i].Code]
				if math.Min(ka, kb) < c.Km && c.Km < math.Max(ka, kb) {
					bracket = true
					break
				}
			}
			if !bracket && x.needsDetails(now) && staleAffects(x, c) && !downstream && !(reportedOK && beyondCrossing(x.Direction, stations[reported], c)) {
				t.CrossingConflicts[c.ID] = append(t.CrossingConflicts[c.ID], x.ID)
				continue
			}
			passed := x.PositionKnown && ((x.Direction == "S" && x.Position > c.Km) || (x.Direction == "N" && x.Position < c.Km))
			if !downstream && positionConflict(x, c, now) {
				relevant := false
				for i := 1; i < len(p.Stops); i++ {
					ka, kb := stations[p.Stops[i-1].Code], stations[p.Stops[i].Code]
					if math.Min(ka, kb) < c.Km && c.Km < math.Max(ka, kb) {
						relevant = true
						break
					}
				}
				if relevant {
					t.CrossingConflicts[c.ID] = append(t.CrossingConflicts[c.ID], x.ID)
					if tr, ok := boardOnlyCrossing(x, c, now, false); ok {
						out[c.ID] = append(out[c.ID], tr)
					}
				}
				continue
			}
			for i := 1; i < len(p.Stops); i++ {
				a, b := p.Stops[i-1], p.Stops[i]
				ka, kb := stations[a.Code], stations[b.Code]
				if !(math.Min(ka, kb) < c.Km && c.Km < math.Max(ka, kb)) {
					continue
				}
				// A stale predicted passage is not a confirmed event. Keep a
				// completed recent passage from actual movements, if available.
				if !(a.ActualD && b.ActualA) {
					if downstream {
						break
					}
					if reportedOK && beyondCrossing(x.Direction, stations[reported], c) {
						if x.PositionKnown && !passed {
							t.CrossingConflicts[c.ID] = append(t.CrossingConflicts[c.ID], x.ID)
						}
						break
					}
					// The board-anchored estimate applies to the immediate leg
					// only; later departures still need their own evidence.
					unresolved := p.Unresolved || p.ReportedDeparture != "" && a.Code != p.ReportedDeparture
					if unresolved && !passed {
						t.CrossingConflicts[c.ID] = append(t.CrossingConflicts[c.ID], x.ID)
						if tr, ok := boardOnlyCrossing(x, c, now, true); ok {
							out[c.ID] = append(out[c.ID], tr)
						}
						break
					}
				}
				if (passed && !(a.ActualD && b.ActualA)) || b.ActualA && !a.ActualD {
					break
				}
				if b.ActualA && b.A < now-240 {
					break
				}
				arrival := b.A
				movingEstimate := false
				if a.ActualD && !b.ActualA && !b.ActualD && x.State == "departed" &&
					x.LastLocation == a.Code && now >= a.D && now-a.D <= retention &&
					p.OrderKnown && x.Ahead == "" && !p.Unresolved && !staleConflict[c.ID] {
					run := t.Runs[a.Code+"/"+b.Code].learnedRun(math.Abs(kb - ka))
					// "<=": chainForward may already have placed the arrival here.
					if run > 0 && a.D+run <= arrival && !blockedSegment(ps, p, a, b, a.D+run) {
						arrival = a.D + run
						movingEstimate = true
					}
				}
				if arrival < a.D || arrival-a.D > 3600 {
					break
				}
				eta := a.D + int64(math.Round(float64(arrival-a.D)*(c.Km-ka)/(kb-ka)))
				if !b.ActualA && eta < now {
					// An expired ETA without a downstream confirmation is unresolved,
					// not a new passage occurring on every poll.
					if (x.PositionKnown && !passed && x.State != "completed") ||
						(x.LastCurrent > 0 && now-x.LastCurrent <= boardFresh && x.CurrentStatus == "R") {
						t.CrossingConflicts[c.ID] = append(t.CrossingConflicts[c.ID], x.ID)
					}
					break
				}
				unc := p.Uncertainty
				if math.Abs(kb-ka) >= 2 {
					unc = max(unc, 150)
				}
				basis := "Station forecast"
				if x.LastDetail > 0 && now-x.LastDetail <= detailFresh && !x.DetailEmpty {
					basis = "Movement-informed forecast"
				}
				if p.Chained {
					basis = "Learned run/dwell from last movement"
				}
				if p.Adjusted {
					basis = "Congestion-adjusted forecast"
				}
				if x.State == "departure overdue" {
					basis = "Departure overdue · uncertain"
				}
				if p.InferredDeparture {
					basis = "Departure unobserved · next-station forecast"
				}
				if p.ReportedDeparture != "" {
					basis = "Departure reported by station boards · estimated passage"
					// Keep the chart marker provisional until movement data
					// supplies the actual departure; this is still a projection.
					t.CrossingConflicts[c.ID] = append(t.CrossingConflicts[c.ID], x.ID)
				}
				if p.QueuedOnPath {
					basis = "Adjusted for train ahead on shared route"
				}
				if movingEstimate {
					basis = "Learned run after observed departure"
				}
				if a.ActualD && b.ActualA {
					basis = observedPassageBasis
				}
				kind := x.Kind
				if kind == "" {
					kind = "Train"
				}
				out[c.ID] = append(out[c.ID], Train{ID: x.ID, Code: x.Code, Direction: x.Direction, Kind: kind, ETA: eta,
					Uncertainty: unc, Basis: basis,
					PassThrough: !p.Unresolved && !p.InferredDeparture && passThroughAtCrossing(x, c, now)})
				break
			}
		}
	}
	for k, trains := range out {
		// The public feed can give two different services the same minute.
		// Never invent a headway or merge them into one closure; widen the
		// individual estimates and identify the ambiguity in their basis.
		for i := 0; i < len(trains); i++ {
			for j := i + 1; j < len(trains); j++ {
				if trains[i].Direction == trains[j].Direction && trains[i].ID != trains[j].ID && trains[i].ETA == trains[j].ETA {
					for _, ix := range []int{i, j} {
						trains[ix].Uncertainty = max(trains[ix].Uncertainty, 150)
						if !strings.Contains(trains[ix].Basis, "equal ETAs") {
							trains[ix].Basis += " · equal ETAs, ordering unknown"
						}
					}
				}
			}
		}
		out[k] = trains
	}
	for k := range t.CrossingConflicts {
		sort.Strings(t.CrossingConflicts[k])
		ids := t.CrossingConflicts[k]
		unique := ids[:0]
		for _, id := range ids {
			if len(unique) == 0 || unique[len(unique)-1] != id {
				unique = append(unique, id)
			}
		}
		t.CrossingConflicts[k] = unique
	}
	st.ValidationMethod = "latest paired published forecast issued before actual event; horizons use actual event minus lead time"
	st.HorizonErrors = t.horizonMetrics()
	if st.Validated > 0 {
		st.MeanAbsError = float64(t.errorSum) / float64(st.Validated)
		st.BaselineMAE = float64(t.baselineErrorSum) / float64(st.Validated)
	}
	return out, st
}
