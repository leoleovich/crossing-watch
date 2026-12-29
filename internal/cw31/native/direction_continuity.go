package native

import (
	"sort"
	"strings"
)

func sameDirectionEndpoint(a, b string) bool {
	return strings.TrimSpace(a) != "" && strings.TrimSpace(b) != "" && strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
}
func directionAhead(dir string, from, to float64) bool {
	if dir == "N" {
		return to < from
	}
	return to > from
}

// Use an already-supported approaching train's exact retained identity only
// when the current running row is still fresh, endpoints agree and current
// route/actual progress does not contradict it. This completes a missing
// field, not a trajectory or a new movement. The previous proof clock is never
// renewed by this fallback.
func (e *Engine) retainMissingFromTrack(req Request, resolved map[string]string) (Request, map[string]string, map[string]dropoutTrack) {
	next, resolved, _, keep := e.retainDirectionFromTrack(req, resolved, nil, false)
	return next, resolved, keep
}

// An explicit field conflicting with an established direction can use the
// same bounded continuity proof only when a current documented route and
// station-coded position independently corroborate that direction.
func (e *Engine) retainDirectionFromTrack(req Request, resolved, corrected map[string]string, allowConflict bool) (Request, map[string]string, map[string]string, map[string]dropoutTrack) {
	var keep map[string]dropoutTrack
	for i, t := range req.Trains {
		if t.Direction != "" && (!allowConflict || !validGateDirection(t.Direction)) || t.Kind != "DART" || t.CurrentStatus != "R" || t.LastCurrent <= 0 || t.LastCurrent > req.Epoch || req.Epoch-t.LastCurrent > 90 {
			continue
		}
		prior, ok := e.dropout.tracks[t.ID]
		if !ok || req.Epoch <= prior.seen || req.Epoch-prior.seen > dropoutTTL || e.dropout.cancelled[t.ID] != 0 {
			continue
		}
		old, known := e.day.State.Meta[t.ID]
		if !known || !validGateDirection(old.Direction) || old.Direction != prior.train.Direction || t.Code != old.Code || t.Code != prior.train.Code ||
			prior.train.CurrentStatus != "R" || !sameDirectionEndpoint(t.Origin, prior.train.Origin) || !sameDirectionEndpoint(t.Destination, prior.train.Destination) {
			continue
		}
		conflict := t.Direction != ""
		if conflict && t.Direction == old.Direction {
			continue
		}
		q := t
		q.Direction = old.Direction
		_, consistent, last := directionMovementProof(q, req.Epoch)
		if !consistent {
			continue
		}
		_, _, priorLast := directionMovementProof(prior.train, prior.seen)
		if last.at > 0 && priorLast.at > 0 && last.km != priorLast.km && !directionAhead(q.Direction, priorLast.km, last.km) {
			continue
		}
		type mark struct {
			order int
			km    float64
		}
		var route []mark
		valid := true
		for _, s := range t.Stops {
			if s.Arrival > req.Epoch || s.Departure > req.Epoch {
				valid = false
				break
			}
			if km, ok := ST[s.Code]; ok && s.Order > 0 && documentedRouteStop(s.Kind) {
				route = append(route, mark{s.Order, km})
			}
		}
		if !valid {
			continue
		}
		sort.Slice(route, func(i, j int) bool { return route[i].order < route[j].order })
		for j := 1; j < len(route); j++ {
			a, b := route[j-1], route[j]
			if a.order >= b.order || a.km == b.km || !directionAhead(q.Direction, a.km, b.km) {
				valid = false
				break
			}
		}
		if !valid {
			continue
		}
		currentStation, priorStation := reportedStation(q), reportedStation(prior.train)
		if conflict && (len(route) < 3 || currentStation == "" || (last.at == 0 && priorLast.at == 0)) {
			continue
		}
		if currentStation != "" && priorStation != "" && currentStation != priorStation && !directionAhead(q.Direction, ST[priorStation], ST[currentStation]) {
			continue
		}
		// Current row must include a usable position or a recent same-service
		// actual movement; a stale bare identity is not continued.
		hasPosition := q.ReportedLat != 0 && q.ReportedLon != 0
		freshActual := last.at > 0 && req.Epoch-last.at <= 180
		if !hasPosition && !freshActual {
			continue
		}
		pending := false
		for cx, eta := range prior.passes {
			km, known := CX[cx]
			if !known || eta+25 < req.Epoch {
				continue
			}
			if last.at > 0 && !directionAhead(q.Direction, last.km, km) {
				continue
			}
			if currentStation != "" && !directionAhead(q.Direction, ST[currentStation], km) {
				continue
			}
			pending = true
			break
		}
		if !pending {
			continue
		}
		if keep == nil {
			req.Trains = append([]Train(nil), req.Trains...)
			keep = map[string]dropoutTrack{}
		}
		req.Trains[i] = q
		if conflict {
			if corrected == nil {
				corrected = map[string]string{}
			}
			corrected[t.ID] = q.Direction
		} else {
			if resolved == nil {
				resolved = map[string]string{}
			}
			resolved[t.ID] = q.Direction
		}
		keep[t.ID] = prior
	}
	return req, resolved, corrected, keep
}

// The normal row update must not turn a retained direction into fresh proof.
// Preserve the original bounded track only if the normal gate solver still
// supports the real service on this issue.
func (e *Engine) preserveRetainedDirectionTracks(keep map[string]dropoutTrack, r Result) {
	for id, prior := range keep {
		supported := false
		for _, ws := range r.Windows {
			for _, w := range ws {
				if w.Unavailable {
					continue
				}
				for _, m := range w.Members {
					if m.ID == id {
						supported = true
					}
				}
			}
		}
		if supported && r.Epoch-prior.seen <= dropoutTTL && e.dropout.cancelled[id] == 0 {
			e.dropout.tracks[id] = prior
		}
	}
}
