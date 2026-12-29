package native

import (
	"sort"
	"strings"
	"time"
)

// These are forecast bounds, not statements about cancellation or barrier state.
// A service missing from every input is never manufactured from the timetable.
const dropoutTTL = 300
const dropoutMaxEventAge = 180
const dropoutLookahead = 900
const dropoutMaxTrains = 4

type dropoutTrack struct {
	train  Train
	seen   int64
	passes map[string]int64
}

type dropoutState struct {
	tracks    map[string]dropoutTrack
	cancelled map[string]int64
}

func (d *dropoutState) cancel(req Request) {
	for _, id := range req.Cancelled {
		if d.cancelled == nil {
			d.cancelled = map[string]int64{}
		}
		d.cancelled[id] = req.Epoch
		delete(d.tracks, id)
	}
	for _, id := range req.ExcludeCarry {
		delete(d.tracks, id)
	}
}

func (d *dropoutState) prune(n int64) {
	for id, tr := range d.tracks {
		if n-tr.seen > dropoutTTL || n < tr.seen {
			delete(d.tracks, id)
		}
	}
	for id, seen := range d.cancelled {
		if n-seen > 4*3600 {
			delete(d.cancelled, id)
		}
	}
}

// Only a fresh, explicit, dated future origin schedule proves that another
// row with this code is not a replacement. A running/ambiguous row still
// cancels the carry, and no movement timestamp or observation clock is renewed.
func distinctFutureDatedService(priorID string, other Train, req Request) bool {
	prior, oldOK := serviceDateOf(priorID)
	next, newOK := serviceDateOf(other.ID)
	if !oldOK || !newOK || next.Sub(prior) != 24*time.Hour ||
		(other.CurrentStatus != "N" && !(other.CurrentStatus == "" && other.State == "scheduled")) ||
		other.LastDetail <= 0 || other.LastDetail > req.Epoch || req.Epoch-other.LastDetail > 120 ||
		other.LastEvent != 0 || other.ReportedLat != 0 || other.ReportedLon != 0 ||
		strings.TrimSpace(other.Origin) == "" || strings.TrimSpace(other.Destination) == "" || strings.TrimSpace(other.LastLocation) != "" {
		return false
	}
	for _, stop := range other.Stops {
		if stop.Arrival != 0 || stop.Departure != 0 {
			return false
		}
	}
	for _, board := range other.Boards {
		if strings.TrimSpace(board.LastLocation) != "" {
			return false
		}
	}
	route := req.Routes[other.ID]
	if len(route) < 2 {
		return false
	}
	first := route[0]
	for _, stop := range route {
		if stop.Arrival != 0 || stop.Departure != 0 {
			return false
		}
		if stop.Order < first.Order {
			first = stop
		}
	}
	if first.Kind != "O" || first.Code == "" || first.ScheduledD <= req.Epoch+dropoutTTL {
		return false
	}
	departureDate := time.Unix(first.ScheduledD+int64(req.UTCOffset), 0).UTC().Format(time.DateOnly)
	return departureDate == next.Format(time.DateOnly)
}

func (d *dropoutState) restore(req Request) ([]Train, map[string]map[string]int64) {
	d.prune(req.Epoch)
	if !req.Available || len(req.Trains) == 0 || len(d.tracks) == 0 {
		return req.Trains, nil
	}
	// Another dated service can be a replacement, but an independently documented
	// future departure is not the approaching train whose row disappeared.
	realIDs := map[string]bool{}
	realCodes := map[string][]Train{}
	for _, tr := range req.Trains {
		realIDs[tr.ID] = true
		code := serviceCode(tr.ID)
		realCodes[code] = append(realCodes[code], tr)
	}
	futureOnly := map[string]bool{}
	var missing []string
	for id, tr := range d.tracks {
		if realIDs[id] {
			continue
		}
		replaced := false
		for _, other := range realCodes[serviceCode(id)] {
			if distinctFutureDatedService(id, other, req) {
				futureOnly[other.ID] = true
			} else {
				replaced = true
			}
		}
		if replaced || req.Epoch <= tr.seen {
			delete(d.tracks, id)
			continue
		}
		isPending := false
		for _, eta := range tr.passes {
			isPending = isPending || req.Epoch <= eta+25
		}
		if !isPending {
			delete(d.tracks, id)
			continue
		}
		missing = append(missing, id)
	}
	// Avoid converting a broad source outage into a schedule-only forecast.
	if len(missing) == 0 || len(missing) > dropoutMaxTrains || len(missing) > len(req.Trains)-len(futureOnly) {
		return req.Trains, nil
	}
	sort.Strings(missing)
	out := append([]Train(nil), req.Trains...)
	allowed := map[string]map[string]int64{}
	for _, id := range missing {
		tr := d.tracks[id]
		future := map[string]int64{}
		for cx, eta := range tr.passes {
			// Allow the already predicted clearance to finish; never start the route over.
			if req.Epoch <= eta+25 {
				future[cx] = eta
			}
		}
		if len(future) == 0 {
			delete(d.tracks, id)
			continue
		}
		out = append(out, carriedMovementAsOf(tr.train, tr.seen))
		allowed[id] = future
	}
	return out, allowed
}

func (d *dropoutState) observe(now int64, offset int, real []Train, result Result, asOf map[string]map[Key]float64) {
	if d.tracks == nil {
		d.tracks = map[string]dropoutTrack{}
	}
	seen := map[string]dropoutTrack{}
	for _, t := range real {
		delete(d.tracks, t.ID) // a real row, even an ineligible one, replaces any saved one
		code, date, ok := strings.Cut(t.ID, "|")
		if !ok || date == "" || code != t.Code || t.Kind != "DART" || !validGateDirection(t.Direction) {
			continue
		}
		dir := 1.0
		if t.Direction == "N" {
			dir = -1
		}
		clock, km := int64(0), 0.0
		for k, v := range asOf[t.ID] {
			x, ok := ST[k.Code]
			stamp := int64(v) - int64(offset)
			if ok && stamp <= now && (stamp > clock || stamp == clock && x*dir > km*dir) {
				clock, km = stamp, x
			}
		}
		if clock <= 0 || now-clock > dropoutMaxEventAge || clock <= d.cancelled[t.ID] ||
			t.CurrentStatus == "N" && t.LastCurrent >= clock {
			continue
		}
		delete(d.cancelled, t.ID)
		// The result gets only already-supported approaching crossings for this service.
		item := dropoutTrack{train: carriedMovementAsOf(t, now), seen: now, passes: map[string]int64{}}
		for cx, ws := range result.Windows {
			if (CX[cx]-km)*dir <= 0 {
				continue
			}
			for _, w := range ws {
				if w.Unavailable {
					continue
				}
				for _, m := range w.Members {
					if m.ID == t.ID && m.ETA > now && m.ETA <= now+dropoutLookahead {
						item.passes[cx] = m.ETA
					}
				}
			}
		}
		if len(item.passes) > 0 {
			seen[t.ID] = item
		}
	}
	for id, t := range seen {
		d.tracks[id] = t
	}
}

func hasCarriedConflict(ws map[string][]GateWindow, carried map[string]map[string]int64) bool {
	if len(carried) == 0 {
		return false
	}
	for _, cycles := range ws {
		for _, w := range cycles {
			if w.Unsupported {
				for _, id := range w.IDs {
					if _, ok := carried[id]; ok {
						return true
					}
				}
			}
		}
	}
	return false
}
