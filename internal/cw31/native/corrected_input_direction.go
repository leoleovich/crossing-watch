package native

// A provider direction field can itself be the corrupted input. Correct it
// on an owned request copy only if stronger independent current route or
// actual movement evidence proves the opposite. If an established direction
// and the explicit provider still agree, only actual movement may reverse it.
func (e *Engine) correctInputDirections(req Request) (Request, map[string]string) {
	if !req.Available || e.day == nil {
		return req, nil
	}
	at := float64(req.Epoch + int64(req.UTCOffset))
	if bs := e.day.State.Boards; len(bs) > 0 && at <= bs[len(bs)-1].At {
		return req, nil
	}
	var corrected map[string]string
	for i, t := range req.Trains {
		if !validGateDirection(t.Direction) || e.dropout.cancelled[t.ID] != 0 {
			continue
		}
		alt := t
		if t.Direction == "N" {
			alt.Direction = "S"
		} else {
			alt.Direction = "N"
		}
		actual := confirmedFutureCrossingDirection(alt, req.Epoch, req.Routes[t.ID])
		old, known := e.day.State.Meta[t.ID]
		if !actual {
			// Do not contradict two agreeing established/provider identity fields
			// using only timetable and board estimates.
			if known && validGateDirection(old.Direction) && old.Direction == t.Direction {
				continue
			}
			independent := e.day.independentDirectionProof(alt, req)
			// A conflicting current field can be resolved by the same
			// independent station-coordinate and ordered downstream
			// boards that corroborate an established missing direction.
			// Require the alternate to be the exact retained identity;
			// never use this to reverse two agreeing direction fields.
			if !independent && known && old.Code != "" && old.Code == alt.Code && old.Direction == alt.Direction {
				independent = e.day.corroboratedMissingDirectionBoards(old, alt, req.Epoch, req.UTCOffset)
			}
			if !independent {
				continue
			}
		}
		// These proofs cannot support both directions: ordered route or actual
		// movements have a single sign. Keep all other raw input fields intact.
		if corrected == nil {
			req.Trains = append([]Train(nil), req.Trains...)
			corrected = map[string]string{}
		}
		req.Trains[i] = alt
		corrected[t.ID] = alt.Direction
	}
	return req, corrected
}
