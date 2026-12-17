package native

import (
	"sort"
	"strings"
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

func (d *dropoutState) restore(req Request) ([]Train, map[string]map[string]int64) {
	d.prune(req.Epoch)
	if !req.Available || len(req.Trains) == 0 || len(d.tracks) == 0 {
		return req.Trains, nil
	}
	// Same code with another service date is not a gap in an earlier service.
	realIDs, realCodes := map[string]bool{}, map[string]bool{}
	for _, tr := range req.Trains {
		realIDs[tr.ID] = true
		realCodes[serviceCode(tr.ID)] = true
	}
	var missing []string
	for id, tr := range d.tracks {
		if realIDs[id] {
			continue
		}
		if realCodes[serviceCode(id)] || req.Epoch <= tr.seen {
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
	if len(missing) == 0 || len(missing) > dropoutMaxTrains || len(missing) > len(req.Trains) {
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
		out = append(out, tr.train)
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
		item := dropoutTrack{train: t, seen: now, passes: map[string]int64{}}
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
