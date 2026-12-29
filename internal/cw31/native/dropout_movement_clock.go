package native

// A carried row is evidence from its original issue, not a new movement
// response. Keep the same five-second actual-stamp tolerance as Day.Ingest,
// but never let a future movement mature solely because time passed during
// a missing feed row. Apply both when saving and when restoring older caches.
func carriedMovementAsOf(t Train, seen int64) Train {
	copied := false
	for i, stop := range t.Stops {
		if stop.Arrival <= seen+5 && stop.Departure <= seen+5 {
			continue
		}
		if !copied {
			t.Stops = append([]Stop(nil), t.Stops...)
			copied = true
		}
		if stop.Arrival > seen+5 {
			t.Stops[i].Arrival = 0
		}
		if stop.Departure > seen+5 {
			t.Stops[i].Departure = 0
		}
	}
	return t
}
