package native

// Reject a board row whose source or actual receipt lies after this forecast.
// BoardSeen values in the tracker can be deliberately aged when a row drops
// off a board; source after Seen alone therefore does not prove a future event.
// Filter only future evidence, on owned slices, before the dropout cache can
// retain it and reinterpret it as a valid observation on a later refresh.
func withoutFutureBoardEvidence(req Request) Request {
	issue := float64(req.Epoch) + float64(req.UTCOffset)
	copied := false
	for i, t := range req.Trains {
		var kept []Board
		for j, b := range t.Boards {
			if boardSourceClock(b.SourceTime) > issue || b.Seen > req.Epoch {
				if kept == nil {
					kept = make([]Board, 0, len(t.Boards)-1)
					kept = append(kept, t.Boards[:j]...)
				}
				continue
			}
			if kept != nil {
				kept = append(kept, b)
			}
		}
		if kept != nil {
			if !copied {
				req.Trains = append([]Train(nil), req.Trains...)
				copied = true
			}
			t.Boards = kept
			req.Trains[i] = t
		}
	}
	return req
}
