package native

import "strings"

// On first sight the direction field may be absent, even though the same
// dated service has an independently ordered route and actual movements
// or corroborating station boards. Ask the same proof functions used to
// repair a contradictory explicit direction; never choose by train code,
// history, or a guessed default. Exactly one direction must be supported.
func (e *Engine) resolveUnclassifiedDirections(req Request, resolved map[string]string) (Request, map[string]string) {
	if e.day == nil || !req.Available {
		return req, resolved
	}
	copied := false
	for i, t := range req.Trains {
		if t.Direction != "" || t.Kind != "DART" || e.dropout.cancelled[t.ID] != 0 {
			continue
		}
		code, date, ok := strings.Cut(t.ID, "|")
		if !ok || date == "" || code != t.Code || strings.TrimSpace(t.Origin) == "" || strings.TrimSpace(t.Destination) == "" {
			continue
		}
		old, known := e.day.State.Meta[t.ID]
		if known && (validGateDirection(old.Direction) || old.Code != t.Code || !sameDirectionEndpoint(old.Origin, t.Origin) || !sameDirectionEndpoint(old.Destination, t.Destination)) {
			continue
		}
		found := ""
		for _, dir := range []string{"N", "S"} {
			q := t
			q.Direction = dir
			if !e.day.independentDirectionProof(q, req) {
				continue
			}
			if found != "" {
				found = ""
				break
			}
			found = dir
		}
		if found == "" {
			continue
		}
		if !copied {
			req.Trains = append([]Train(nil), req.Trains...)
			copied = true
		}
		if resolved == nil {
			resolved = map[string]string{}
		}
		req.Trains[i].Direction = found
		resolved[t.ID] = found
		if known {
			old.Direction = found
			e.day.State.Meta[t.ID] = old
		}
	}
	return req, resolved
}

// The movement feed may give uncertain time gaps between adjacent stops.
// Direction is nevertheless independently supported if actual stations are
// monotonically ordered, the documented timetable agrees, the current
// coordinate matches the latest actual station, and coherent fresh boards
// describe that station and a future crossing in the same direction.
// None of these proofs substitutes a new arrival or departure time.
func (d *Day) corroboratedUnclassifiedBoardDirection(t Train, req Request) bool {
	if !corroboratedDirection(t, req.Epoch) {
		return false
	}
	old := TrainMeta{Code: t.Code, Origin: t.Origin, Destination: t.Destination}
	if !corroboratedScheduledDirection(old, t, req.Epoch) {
		return false
	}
	_, consistent, last := directionMovementProof(t, req.Epoch)
	station := reportedStation(t)
	if !consistent || station == "" || last.at == 0 || ST[station] != last.km {
		return false
	}
	sign := 1.0
	if t.Direction == "N" {
		sign = -1
	}
	schedule, ok := documentedDirectionSchedule(t.Stops, sign)
	if !ok {
		return false
	}
	route := make([]string, 0, len(schedule))
	for _, s := range schedule {
		route = append(route, s.code)
	}
	return d.corroboratedDirectionBoardRoute(old, t, req.Epoch, req.UTCOffset, route, true)
}

// All direction repairs consume the same independent evidence. Existing
// agreeing raw and retained directions still require the stronger actual
// proof before reversal (the caller enforces this).
func (d *Day) independentDirectionProof(t Train, req Request) bool {
	if confirmedFutureCrossingDirection(t, req.Epoch, req.Routes[t.ID]) || d.corroboratedApproachDirection(t, req) || d.corroboratedScheduledDirection(t, req) {
		return true
	}
	code, date, ok := strings.Cut(t.ID, "|")
	if !ok || date == "" || code != t.Code || t.Kind != "DART" || strings.TrimSpace(t.Origin) == "" || strings.TrimSpace(t.Destination) == "" {
		return false
	}
	if old, known := d.State.Meta[t.ID]; known && (old.Code != t.Code || !sameDirectionEndpoint(old.Origin, t.Origin) || !sameDirectionEndpoint(old.Destination, t.Destination)) {
		return false
	}
	if d.corroboratedOriginSchedule(t, req, true) || d.corroboratedUnclassifiedBoardDirection(t, req) || d.corroboratedRouteBoardDirection(t, req, true) {
		return true
	}
	old, known := d.State.Meta[t.ID]
	return known && validGateDirection(old.Direction) && old.Direction != t.Direction &&
		d.routeBoardDirection(t, req, false, true)
}
