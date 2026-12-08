package main

import "math"

const movementCarryAge int64 = 150
const movementCarryBasis = "Projected from last train movement"

type carryEstimate struct {
	train  Train
	issued int64
}

// Keep a briefly interrupted train on the normal forecast timeline. Only use
// a route already present in the tracker. Confirmed downstream progress,
// missing route evidence, expiry, and genuine held trains can't resurrect it.
func (s *Store) carryProjections(pred map[string][]Train, t *Tracker, now int64, hasInputs bool) int {
	next := make(map[string]map[string]carryEstimate)
	added := 0
	for _, c := range crossings {
		trains := make(map[string]carryEstimate)
		for _, e := range pred[c.ID] {
			if e.ID != "" && e.ETA > now && e.ETA <= now+3600 {
				trains[e.ID] = carryEstimate{e, now}
			} else if e.ID != "" {
				trains[e.ID] = carryEstimate{} // do not duplicate actual passages
			}
		}
		if hasInputs {
			for _, id := range t.CrossingConflicts[c.ID] {
				if _, exists := trains[id]; exists {
					continue
				}
				x := t.Trains[id]
				if !eligibleCarry(x, c, now) {
					continue
				}
				prior := s.movementCarry[c.ID][id]
				if eta, ok := projectedMovement(t, x, c, now); ok {
					tr := carriedTrain(x, eta)
					pred[c.ID] = append(pred[c.ID], tr)
					// A direct observation may be reused, but cannot re-date
					// a lost forecast if the next poll still lacks an anchor.
					trains[id] = carryEstimate{tr, x.LastEvent}
					added++
					continue
				}
				if prior.train.ID == id && now >= prior.issued && now-prior.issued <= movementCarryAge &&
					prior.train.ETA > now && x.State != "departure overdue" && x.State != "at station" {
					tr := carriedTrain(x, prior.train.ETA)
					pred[c.ID] = append(pred[c.ID], tr)
					trains[id] = prior
					added++
				}
			}
		}
		next[c.ID] = trains
	}
	if hasInputs {
		s.movementCarry = next
	}
	return added
}

func eligibleCarry(x *TrackedTrain, c Crossing, now int64) bool {
	if x == nil || x.ID == "" || x.State == "completed" || x.Direction != "N" && x.Direction != "S" ||
		x.LastSeen <= 0 || now-x.LastSeen > movementCarryAge || x.LastSeen > now ||
		!staleAffects(x, c) {
		return false
	}
	if x.PositionKnown && beyondCrossing(x.Direction, x.Position, c) {
		return false
	}
	if p, ok := reportedBoardStation(x, now); ok && beyondCrossing(x.Direction, stations[p], c) {
		return false
	}
	return true
}

func carriedTrain(x *TrackedTrain, eta int64) Train {
	kind := x.Kind
	if kind == "" {
		kind = "Train"
	}
	return Train{ID: x.ID, Code: x.Code, Direction: x.Direction, Kind: kind, ETA: eta, Uncertainty: 150, Basis: movementCarryBasis}
}

func projectedMovement(t *Tracker, x *TrackedTrain, c Crossing, now int64) (int64, bool) {
	if !x.PositionKnown || x.LastEvent <= 0 || x.LastEvent > now || now-x.LastEvent > movementCarryAge ||
		x.Ahead != "" || (x.State != "departed" && x.State != "stale" && x.State != "unconfirmed") {
		return 0, false
	}
	plan := t.LastPlans[x.ID]
	for i := 1; i < len(plan); i++ {
		a, b := plan[i-1], plan[i]
		ka, oka := stations[a.Code]
		kb, okb := stations[b.Code]
		if !oka || !okb || a.Code != x.LastLocation || !a.ActualD || a.D != x.LastEvent || b.ActualA || b.ActualD ||
			!(x.Direction == "S" && ka < c.Km && c.Km < kb || x.Direction == "N" && kb < c.Km && c.Km < ka) {
			continue
		}
		// A fresh published station time gives the pace on this run;
		// otherwise use the learned running time for the same directed leg.
		run := b.BaseA - a.D
		dist := math.Abs(kb - ka)
		if !b.PublishedA || !plausibleRun(run, dist) {
			run = t.Runs[a.Code+"/"+b.Code].learnedRun(dist)
		}
		if run <= 0 {
			return 0, false
		}
		eta := a.D + int64(math.Round(float64(run)*(c.Km-ka)/(kb-ka)))
		return eta, eta > now && eta <= now+3600
	}
	return 0, false
}
