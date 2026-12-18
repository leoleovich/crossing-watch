package app

// cw31GuardConflictingMovement keeps timetable data but quarantines an isolated
// arrival/departure pair contradicted by that train's own fresh movement reply.
// An early clock alone is not enough. Keep corroborated progress and never add
// an event. Operate on owned slices so diagnostics retain the provider's raw data.
func cw31GuardConflictingMovement(req cw31Request) cw31Request {
	const maxAge, early, future = 150, 600, 120
	copied := false
	for i, t := range req.Trains {
		if t.CurrentStatus != "R" || (t.Direction != "N" && t.Direction != "S") || t.LastLocation == "" {
			continue
		}
		for j, s := range t.Stops {
			a, d := s.Arrival, s.Departure
			if s.Code != t.LastLocation || s.Order <= 0 || s.Kind != "S" || a <= 0 || d < a || d-a > 60 || d > req.Epoch ||
				t.LastEvent != d || s.ScheduledA-a < early || s.ExpectedA <= req.Epoch+future ||
				s.Updated <= 0 || s.Updated > req.Epoch || req.Epoch-s.Updated > maxAge {
				continue
			}
			upstream := make(map[int]bool)
			corroborated := false
			for k, u := range t.Stops {
				if k == j {
					continue
				}
				if u.Arrival > 0 && u.Arrival <= req.Epoch || u.Departure > 0 && u.Departure <= req.Epoch {
					corroborated = true
					break
				}
				if u.Code != s.Code && u.Order > 0 && u.Order < s.Order && (u.Kind == "O" || u.Kind == "S") &&
					u.Updated == s.Updated && u.ScheduledD > 0 && u.ExpectedD > req.Epoch+future && u.ExpectedD <= s.ExpectedA {
					upstream[u.Order] = true
				}
			}
			if corroborated || len(upstream) < 2 {
				continue
			}
			if !copied {
				req.Trains = append([]TrainDiagnostic(nil), req.Trains...)
				copied = true
			}
			t.Stops = append([]Stop(nil), t.Stops...)
			t.Stops[j].Arrival, t.Stops[j].Departure = 0, 0
			t.LastEvent, t.LastLocation, t.State = 0, "", "scheduled"
			// A board's repeated text for the same reported place is not a
			// second movement stamp. The remaining timings stay available.
			t.Boards = append([]BoardObservation(nil), t.Boards...)
			for k, b := range t.Boards {
				loc, _ := boardReportedLocation(b.LastLocation)
				if loc == s.Code {
					t.Boards[k].LastLocation = ""
				}
			}
			req.Trains[i] = t
			break
		}
	}
	return req
}
