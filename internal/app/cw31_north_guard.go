package app

import "strings"

// cw31CurrentOnlyNorthOfCorridor catches a running, northbound, current-feed-only
// DART with no journey or nearby-board evidence, already well north of Connolly.
// The envelope is deliberately narrower than the recorded position screen. It is
// not an immediate-crossing proximity estimate or a physical gate observation.
func cw31CurrentOnlyNorthOfCorridor(t TrainDiagnostic, now int64) bool {
	if t.Direction != "N" || t.CurrentStatus != "R" || !strings.HasPrefix(t.Code, "E") ||
		(t.Kind != "" && t.Kind != "DART") || strings.TrimSpace(t.Origin) != "" ||
		strings.TrimSpace(t.Destination) != "" || t.LastEvent != 0 || t.LastDetail != 0 ||
		t.LastCurrent <= 0 || t.LastCurrent > now || now-t.LastCurrent > 60 ||
		(t.LastBoard != 0 && (t.LastBoard > now || now-t.LastBoard <= 120)) ||
		len(t.Boards) != 0 || len(t.Stops) != 0 {
		return false
	}
	return t.ReportedLat >= 53.370 && t.ReportedLat <= 53.390 &&
		t.ReportedLon >= -6.230 && t.ReportedLon <= -6.100
}

// Keep diagnostics unchanged. Filter only the forecast engine's input copy, before it
// can both create a future closure and push other trains through its headway logic.
func cw31FilterCurrentOnlyGhosts(req cw31Request) cw31Request {
	if !req.Available {
		return req
	}
	var kept []TrainDiagnostic
	for i, t := range req.Trains {
		if cw31CurrentOnlyNorthOfCorridor(t, req.Epoch) {
			req.ExcludeCarry = append(req.ExcludeCarry, t.ID)
			if kept == nil {
				kept = make([]TrainDiagnostic, 0, len(req.Trains)-1)
				kept = append(kept, req.Trains[:i]...)
			}
			continue
		}
		if kept != nil {
			kept = append(kept, t)
		}
	}
	if kept != nil {
		req.Trains = kept
		// If there is no other train evidence, fail unavailable, not "road open."
		req.Available = len(kept) != 0
	}
	return req
}
