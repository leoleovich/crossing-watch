package native

import (
	"math"
	"slices"
	"strings"
)

// quarantineContradictedMovement acts only on a downstream, very early
// arrival/departure pair contradicted by a newer actual upstream stop,
// the current station-coded position, and fresh concordant station boards.
// Raw diagnostics are untouched. Remember exact bad timestamps so a carried
// movement row cannot reintroduce them. A revised timestamp remains usable.
func (d *Day) quarantineContradictedMovement(t Train, issue float64, offset int64) Train {
	n := int64(issue) - offset
	known := d.State.ContradictedStamps[t.ID]
	current := reportedStation(t)
	if t.CurrentStatus == "R" && current != "" && current == t.LastLocation &&
		t.LastCurrent > 0 && n >= t.LastCurrent && n-t.LastCurrent <= 60 && t.LastDetail > 0 && n >= t.LastDetail && n-t.LastDetail <= 120 {
		// The ordered stop list must identify a unique route visit.
		seenCodes := map[string]bool{}
		seenOrders := map[int]bool{}
		valid := true
		var here Stop
		for _, s := range t.Stops {
			if s.Order <= 0 || seenCodes[s.Code] || seenOrders[s.Order] {
				valid = false
				break
			}
			seenCodes[s.Code] = true
			seenOrders[s.Order] = true
			if s.Code == current {
				here = s
			}
		}
		at := int64(math.Max(float64(here.Arrival), float64(here.Departure)))
		if valid && here.Order > 0 && here.Kind == "S" && at > 0 && at == t.LastEvent && n >= at && n-at <= 300 {
			latest := 0.0
			for _, b := range t.Boards {
				if age := d.boardRowAge(b, issue); age >= 0 && age <= 45 {
					latest = math.Max(latest, boardSourceClock(b.SourceTime))
				}
			}
			matched := map[string]Board{}
			if latest > 0 {
				for _, b := range t.Boards {
					if age := d.boardRowAge(b, issue); age < 0 || age > 45 || latest-boardSourceClock(b.SourceTime) > 10 || b.LastLocation == "" {
						continue
					}
					phase, name, _ := strings.Cut(b.LastLocation, " ")
					if (phase != "Arrived" && phase != "Departed") || d.names[name] != current {
						matched = nil
						break
					}
					matched[b.Station] = b
				}
			}
			if d.reversedDepartureCorroborated(t, here, matched, offset) {
				known = d.quarantineStamp(t.ID, Key{Code: current, Event: "D"}, float64(here.Departure+offset))
				if d.State.ContradictedDepartureBoardBefore == nil {
					d.State.ContradictedDepartureBoardBefore = make(map[string]map[string]float64)
				}
				if d.State.ContradictedDepartureBoardBefore[t.ID] == nil {
					d.State.ContradictedDepartureBoardBefore[t.ID] = make(map[string]float64)
				}
				for _, b := range matched {
					m := d.State.ContradictedDepartureBoardBefore[t.ID]
					m[current] = math.Max(m[current], boardSourceClock(b.SourceTime))
				}
			}
			if len(matched) >= 2 {
				for _, bad := range t.Stops {
					// A full isolated short-dwell pair at a later passenger stop,
					// occurring before the newer upstream actual, with expected
					// arrival still ahead on independent station data.
					if bad.Order <= here.Order || bad.Kind != "S" || bad.Arrival <= 0 || bad.Departure < bad.Arrival || bad.Departure-bad.Arrival > 60 ||
						bad.Departure > at-60 || bad.ScheduledA-bad.Arrival < 600 ||
						matched[bad.Code].ExpectedArrival <= n+120 {
						continue
					}
					coherent := true
					for _, s := range t.Stops {
						if s.Code == bad.Code {
							continue
						}
						// Do not quarantine a pair if another downstream movement is
						// consistent with having already passed it.
						if s.Order >= bad.Order && (s.Arrival > 0 || s.Departure > 0) {
							coherent = false
							break
						}
						if s.Order > here.Order && s.Order < bad.Order && (s.Arrival > 0 || s.Departure > 0) {
							coherent = false
							break
						}
					}
					if !coherent {
						continue
					}
					for _, e := range []struct {
						k Key
						v int64
					}{{Key{Code: bad.Code, Event: "A"}, bad.Arrival}, {Key{Code: bad.Code, Event: "D"}, bad.Departure}} {
						known = d.quarantineStamp(t.ID, e.k, float64(e.v+offset))
					}
				}
			}
		}
	}
	return stripContradictedMovement(t, known, offset)
}

func stripContradictedMovement(t Train, known map[Key]map[float64]bool, offset int64) Train {
	if len(known) == 0 {
		return t
	}
	copied := false
	for i, s := range t.Stops {
		a := s.Arrival > 0 && known[Key{Code: s.Code, Event: "A"}][float64(s.Arrival+offset)]
		b := s.Departure > 0 && known[Key{Code: s.Code, Event: "D"}][float64(s.Departure+offset)]
		if !a && !b {
			continue
		}
		if !copied {
			t.Stops = append([]Stop(nil), t.Stops...)
			copied = true
		}
		if a {
			t.Stops[i].Arrival = 0
		}
		if b {
			t.Stops[i].Departure = 0
		}
	}
	return t
}

// reversedDepartureCorroborated requires a newer actual arrival, a coherent
// earlier stop after the suspect departure, current station position and
// concordant Arrived boards. The departure's exact value—not the valid
// arrival or later correction—is excluded.
func (d *Day) reversedDepartureCorroborated(t Train, here Stop, matched map[string]Board, offset int64) bool {
	if here.Arrival <= 0 || here.Departure <= 0 || here.Departure > here.Arrival-60 ||
		len(matched) == 0 || (len(matched) < 2 && matched[here.Code].Station == "") {
		return false
	}
	for _, b := range matched {
		if !strings.HasPrefix(b.LastLocation, "Arrived ") || boardSourceClock(b.SourceTime) < float64(here.Arrival+offset) {
			return false
		}
	}
	var prev Stop
	for _, s := range t.Stops {
		if s.Order > here.Order && (s.Arrival > 0 || s.Departure > 0) {
			return false
		}
		if s.Order < here.Order && s.Order > prev.Order {
			prev = s
		}
	}
	return prev.Order > 0 && prev.Kind == "S" && prev.Arrival > 0 &&
		prev.Departure >= prev.Arrival && prev.Departure >= here.Departure+60 &&
		prev.Departure <= here.Arrival &&
		!d.State.ContradictedStamps[t.ID][Key{Code: prev.Code, Event: "A"}][float64(prev.Arrival+offset)] &&
		!d.State.ContradictedStamps[t.ID][Key{Code: prev.Code, Event: "D"}][float64(prev.Departure+offset)]
}

func (d *Day) quarantineStamp(id string, k Key, value float64) map[Key]map[float64]bool {
	if d.State.ContradictedStamps == nil {
		d.State.ContradictedStamps = make(map[string]map[Key]map[float64]bool)
	}
	known := d.State.ContradictedStamps[id]
	if known == nil {
		known = map[Key]map[float64]bool{}
		d.State.ContradictedStamps[id] = known
	}
	if known[k] == nil {
		known[k] = map[float64]bool{}
	}
	known[k][value] = true
	stamps := d.State.Stamps[id][k]
	out := make([]Stamp, 0, len(stamps))
	for _, x := range stamps {
		if x.Time != value {
			out = append(out, x)
		}
	}
	if len(out) == 0 {
		delete(d.State.Stamps[id], k)
	} else {
		d.State.Stamps[id][k] = out
	}
	return known
}

// sanitizeMovementRequest examines independent source chronology before any
// direction proof or gate fitting. The direction field is not used as
// evidence of chronology; this function cannot assign a direction.
// Keep the original caller-owned raw rows unchanged.
func (d *Day) sanitizeMovementRequest(req Request, issue float64, discover bool) Request {
	if len(d.State.Boards) > 0 && issue <= d.State.Boards[len(d.State.Boards)-1].At {
		return req
	}
	d.boardOffset = int64(req.UTCOffset)
	copied := false
	for i, t := range req.Trains {
		var filtered Train
		if discover {
			filtered = d.quarantineContradictedMovement(t, issue, int64(req.UTCOffset))
		} else {
			filtered = stripContradictedMovement(t, d.State.ContradictedStamps[t.ID], int64(req.UTCOffset))
		}
		if slices.Equal(t.Stops, filtered.Stops) {
			continue
		}
		if !copied {
			req.Trains = append([]Train(nil), req.Trains...)
			copied = true
		}
		req.Trains[i] = filtered
	}
	return req
}
