package app

import (
	"sort"
)

// Retain a service for as long as the feeds still report it. Old terminal or
// exit events may conflict with current boards; evicting on those events alone
// loses the evidence and causes rediscovery on every poll.
func (t *Tracker) evict(now int64) {
	for id, x := range t.Trains {
		if now-x.LastSeen > retention {
			delete(t.Trains, id)
			t.Stats.Evicted++
		}
	}
}
func (x *TrackedTrain) needsDetails(now int64) bool {
	if x.LastCurrent > 0 && now-x.LastCurrent <= boardFresh {
		return true
	}
	for k, r := range x.Board {
		if now-x.BoardSeen[k] <= boardFresh && min(r.A, r.D) <= now+1200 && max(r.A, r.D) >= now-600 {
			return true
		}
	}
	return x.LastDetail > 0 && now-x.LastSeen <= boardFresh
}
func (t *Tracker) candidates(now int64, budget int) []*TrackedTrain {
	out := []*TrackedTrain{}
	for _, x := range t.Trains {
		if x.needsDetails(now) {
			out = append(out, x)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].LastAttempt != out[j].LastAttempt {
			return out[i].LastAttempt < out[j].LastAttempt
		}
		return out[i].ID < out[j].ID
	})
	if len(out) > budget {
		out = out[:budget]
	}
	return out
}
func (x *TrackedTrain) updateState(now int64) {
	x.State = "scheduled"
	x.PositionKnown = false
	x.Ahead = ""
	x.Dwell = 0
	last, ok := x.latest()
	if ok {
		x.LastEvent = max(last.Arrival, last.Departure)
		x.Position = stations[last.Code]
		x.PositionKnown = true
		x.LastLocation = last.Code
		if last.Departure > 0 {
			x.State = "departed"
		} else if last.Arrival > 0 {
			x.State = "at station"
			x.Dwell = max(0, now-last.Arrival)
			expected := last.ExpectedD
			if b, yes := x.Board[last.Code]; yes && x.BoardSeen[last.Code] >= last.Updated {
				expected = max(expected, b.D)
			}
			if last.Kind == "D" || last.Kind == "DESTINATION" {
				x.State = "completed"
			} else if expected > 0 && now > expected {
				x.State = "departure overdue"
			}
		}
	}
	if x.LastDetail == 0 || now-x.LastDetail > detailFresh || x.DetailEmpty {
		if x.needsDetails(now) {
			x.State = "unconfirmed"
		}
	}
	if now-x.LastSeen > boardFresh {
		x.State = "stale"
	}
}
