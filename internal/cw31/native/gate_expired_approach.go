package native

import (
	"maps"
	"math"
	"slices"
	"strings"

	"crossingwatch/internal/corridor"
)

type expiredApproach struct {
	id, crossing string
	eta          float64
	pastOnly     bool
}

// A corroborated, fresh board departure may still lack its actual movement
// timestamp. If the current train report and adjacent station arrival
// corroborate that approach, use the next station board's estimate and the
// existing trajectory's remaining running time to reconsider an expired
// passage. Never derive a passage timestamp from the current polling time.
func (d *Day) expiredApproachCandidates(in GateInput, raw map[string][]GateWindow, held gateTimes, trains map[string]Train, epoch int64, prior groupingHistory) []expiredApproach {
	var out []expiredApproach
	if in.PredictEvent == nil {
		return out
	}
	for _, cx := range CrossingOrder {
		params := crossingGateParams(cx, in.Over)
		for _, id := range orderedKeys(in.Directions) {
			dn := in.Directions[id]
			t := trains[id]
			if t.Kind != "DART" || !validGateDirection(dn) || t.Direction != dn || t.CurrentStatus != "R" || t.LastCurrent <= 0 || epoch < t.LastCurrent || epoch-t.LastCurrent > 60 ||
				crossingProfileFor(cx).direction[dn].rear.applies(id) {
				continue
			}
			if _, carried := in.CarryCrossings[id]; carried {
				continue
			}
			q, ok := in.Forecasts[id][Key{Code: "cx", Event: cx}]
			if !ok || !finite(q[0]) || forecastWallSecond(q[0]+params.release, int(d.boardOffset)) > epoch || in.Issue-q[0] > 120 {
				continue
			}
			if h := held[cx][id]; h > 0 && forecastWallSecond(h+params.release, int(d.boardOffset)) > epoch {
				continue
			}
			active := false
			for _, w := range raw[cx] {
				if forecastWallSecond(w.End, int(d.boardOffset)) <= epoch {
					continue
				}
				for _, x := range w.IDs {
					if x == id {
						active = true
						break
					}
				}
			}
			if active {
				continue
			}
			st := in.Stamps[id]
			if _, seen := VisiblePassage(dn, cx, st); seen {
				continue
			}
			trigger, has := gateTrigger(cx, dn)
			ev := st[trigger]
			if !has || ev <= 0 || ev > in.Issue {
				continue
			}
			before, after, ok := corridor.Bracket(dn, CX[cx], orderedKeys(ST))
			if !ok || reportedStation(t) != before || st[Key{Code: before, Event: "D"}] > 0 {
				continue
			}
			arr := st[Key{Code: before, Event: "A"}]
			missingArrival := arr <= 0
			if missingArrival {
				// Movement publication can omit the entire intermediate station.
				// The observed departure one station behind, independent coded
				// position at the adjacent approach, and fresh same-service
				// downstream board consensus still identify the approach.
				// Do not invent its missing arrival or departure timestamp.
				if !d.expiredMissingAdjacentArrival(t, dn, before, trigger, ev, in.Issue) {
					continue
				}
			} else if arr > in.Issue || in.Issue-arr > 300 {
				continue
			}
			// Retain the identity of this specific adjacent approach. The
			// same provider's latest downstream boards must agree that
			// it has departed this station, not merely be scheduled there.
			expected, ok := d.freshDepartureArrival(t, before, after, in.Issue)
			if !ok || expected < in.Issue || expected > in.Issue+120 {
				continue
			}
			downstream, ok := in.PredictEvent(id, Key{Code: after, Event: "A"})
			if !ok || !finite(downstream) {
				continue
			}
			remaining := downstream - q[0]
			if remaining < 1 || remaining > 90 {
				continue
			}
			eta := expected - remaining
			// If the previous still-supported trajectory agrees with the
			// confirmed approach markers, keep the middle of the three
			// available estimates rather than replacing an expired
			// passage with a much later minute-resolution board estimate.
			if missingArrival {
				// A newly published board departure is usually received after
				// the train has reached or passed this crossing. It corroborates
				// continuity of an already due passage, not a new future ETA.
				v, ok := d.expiredMissingArrivalMiddle(prior, in, id, cx, before, trigger, q[0], eta, params.release, epoch)
				if !ok {
					continue
				}
				eta = v
			} else if v, ok := prior.expiredApproachMiddle(in, id, cx, before, trigger, q[0], eta, params.release, epoch, int(d.boardOffset)); ok {
				eta = v
			}
			if eta <= q[0] || eta-q[0] > 120 || forecastWallSecond(eta+params.release, int(d.boardOffset)) <= epoch || eta > in.Issue+90 ||
				eta-(ev+triggerOffset(dn, params)) < gateMinLead || eta-(ev+triggerOffset(dn, params)) > gateMaxLead {
				continue
			}
			out = append(out, expiredApproach{id: id, crossing: cx, eta: eta, pastOnly: missingArrival})
		}
	}
	return out
}

// The alternate evidence is intentionally stricter than the observed-arrival
// path. Require the exact final retained departure at the immediately
// preceding corridor station, not an arbitrary older movement or coordinate.
func (d *Day) expiredMissingAdjacentArrival(t Train, dn, before string, trigger Key, ev, issue float64) bool {
	if trigger.Event != "D" || trigger.Code == before || ev <= 0 || ev > issue || issue-ev > 300 ||
		t.State != "departed" || t.LastLocation != trigger.Code ||
		float64(t.LastEvent+d.boardOffset) != ev || reportedStation(t) != before {
		return false
	}
	codes := make([]string, 0, len(ST)-1)
	for _, code := range orderedKeys(ST) {
		if code != before {
			codes = append(codes, code)
		}
	}
	previous, _, ok := corridor.Bracket(dn, ST[before], codes)
	return ok && previous == trigger.Code
}

// Require an actual issue-to-issue adjacent Arrived→Departed board transition
// and an independently supported earlier forecast of a passage already due.
// Never extrapolate this fallback through repeated stale board refreshments.
func (d *Day) expiredMissingArrivalMiddle(old groupingHistory, in GateInput, id, cx, before string, trigger Key, stock, board, release float64, epoch int64) (float64, bool) {
	offset := int(d.boardOffset)
	if d.State == nil || len(d.State.Boards) < 2 || old.issue <= 0 || in.Issue <= old.issue || in.Issue-old.issue > 90 ||
		!maps.Equal(old.evidence[id], in.Stamps[id]) || old.evidence[id][trigger] <= 0 {
		return 0, false
	}
	previous, current := d.State.Boards[len(d.State.Boards)-2], d.State.Boards[len(d.State.Boards)-1]
	a, b := previous.Rows[id].LatestLocation, current.Rows[id].LatestLocation
	ap, an, _ := strings.Cut(a.LastLocation, " ")
	bp, bn, _ := strings.Cut(b.LastLocation, " ")
	if previous.At != old.issue || current.At != in.Issue || ap != "Arrived" || bp != "Departed" ||
		d.names[an] != before || d.names[bn] != before ||
		a.SourceTime <= 0 || a.SourceTime > previous.At || previous.At-a.SourceTime > 45 ||
		b.SourceTime <= a.SourceTime || b.SourceTime > in.Issue || in.Issue-b.SourceTime > 45 {
		return 0, false
	}
	t := old.trains[id]
	if t.state != "departed" || t.location != trigger.Code || reportedStation(Train{ReportedLat: t.lat, ReportedLon: t.lon}) != before {
		return 0, false
	}
	q, ok := old.estimates[id][Key{Code: "cx", Event: cx}]
	if !ok || !finite(q[0]) || q[0] <= old.issue || q[0] <= stock || q[0] >= board ||
		forecastWallSecond(q[0], offset) > epoch || forecastWallSecond(q[0]+release, offset) <= epoch || old.holds[cx][id] > 0 {
		return 0, false
	}
	for _, w := range old.windows[cx] {
		if !w.Unsupported && w.Start <= old.issue && forecastWallSecond(w.End, offset) > epoch && slices.Contains(w.IDs, id) {
			return q[0], true
		}
	}
	return 0, false
}

// A missing-arrival recovery does not authorize shifting other independent
// future windows or adding a future passage. Re-solve and verify both.
func (r expiredApproach) preservesFuture(in, alternative GateInput, raw, next map[string][]GateWindow, held, nextHeld gateTimes, epoch int64, offset int) bool {
	if !r.pastOnly {
		return true
	}
	eta, ok := coordinateVisiblePassage(alternative, nextHeld, r.crossing, r.id)
	if !ok || forecastWallSecond(eta, offset) > epoch ||
		!coordinatePreservesFuturePassages(in.Issue, offset, in, alternative, raw, next, held, nextHeld) ||
		!coordinatePreservesFuturePassages(in.Issue, offset, alternative, in, next, raw, nextHeld, held) {
		return false
	}
	for _, cx := range CrossingOrder {
		for _, w := range raw[cx] {
			if w.Unsupported || forecastWallSecond(w.End, offset) <= epoch || forecastWallSecond(w.Start, offset) >= epoch+1800 {
				continue
			}
			for _, id := range w.IDs {
				a, aok := coordinateVisiblePassage(in, held, cx, id)
				b, bok := coordinateVisiblePassage(alternative, nextHeld, cx, id)
				if aok && forecastWallSecond(a, offset) > epoch && (!bok || forecastWallSecond(a, offset) != forecastWallSecond(b, offset)) {
					return false
				}
			}
			if forecastWallSecond(w.Start, offset) <= epoch {
				continue
			}
			found := false
			for _, v := range next[cx] {
				if !v.Unsupported && forecastWallSecond(v.Start, offset) == forecastWallSecond(w.Start, offset) &&
					forecastWallSecond(v.End, offset) == forecastWallSecond(w.End, offset) && slices.Equal(v.IDs, w.IDs) {
					found = true
					break
				}
			}
			if !found {
				return false
			}
		}
	}
	return true
}

func (d *Day) freshDepartureArrival(t Train, before, after string, issue float64) (float64, bool) {
	newest := 0.0
	for _, row := range t.Boards {
		age := d.boardRowAge(row, issue)
		if age >= 0 && age <= 45 {
			newest = math.Max(newest, boardSourceClock(row.SourceTime))
		}
	}
	if newest <= 0 {
		return 0, false
	}
	matched := map[string]bool{}
	arrival := 0.0
	for _, row := range t.Boards {
		age := d.boardRowAge(row, issue)
		if age < 0 || age > 45 || newest-boardSourceClock(row.SourceTime) > 10 || row.LastLocation == "" {
			continue
		}
		phase, name, _ := strings.Cut(row.LastLocation, " ")
		if phase != "Departed" || d.names[name] != before {
			return 0, false
		}
		matched[row.Station] = true
		if row.Station == after && row.ExpectedArrival > 0 {
			arrival = float64(row.ExpectedArrival + d.boardOffset)
		}
	}
	return arrival, len(matched) >= 2 && arrival > 0
}

func (r expiredApproach) retry(in GateInput) GateInput {
	out := in
	out.Forecasts = maps.Clone(in.Forecasts)
	out.Forecasts[r.id] = maps.Clone(in.Forecasts[r.id])
	k := Key{Code: "cx", Event: r.crossing}
	q := out.Forecasts[r.id][k]
	delta := r.eta - q[0]
	q[0] += delta
	q[1] += delta
	q[2] += delta
	out.Forecasts[r.id][k] = q
	return out
}

func (r expiredApproach) recovered(raw map[string][]GateWindow, epoch int64, offset int) bool {
	for _, w := range raw[r.crossing] {
		if w.Unsupported || forecastWallSecond(w.Start, offset) > epoch || forecastWallSecond(w.End, offset) <= epoch {
			continue
		}
		for _, id := range w.IDs {
			if id == r.id {
				return true
			}
		}
	}
	return false
}

// The earlier issue is not a new actual stamp. Use its predicted passage
// only when it is the strictly intermediate estimate and the train has
// the same observed adjacent arrival and trigger in both issues. An
// already-held passage is not an independent time estimate.
func (old groupingHistory) expiredApproachMiddle(in GateInput, id, cx, before string, trigger Key, stock, board, release float64, epoch int64, offset int) (float64, bool) {
	if old.issue <= 0 || in.Issue <= old.issue || in.Issue-old.issue > 90 {
		return 0, false
	}
	arr := Key{Code: before, Event: "A"}
	if old.evidence[id][arr] <= 0 || old.evidence[id][arr] != in.Stamps[id][arr] || old.evidence[id][trigger] <= 0 || old.evidence[id][trigger] != in.Stamps[id][trigger] {
		return 0, false
	}
	q, ok := old.estimates[id][Key{Code: "cx", Event: cx}]
	if !ok || !finite(q[0]) || q[0] <= old.issue || q[0] <= stock || q[0] >= board || forecastWallSecond(q[0]+release, offset) <= epoch || old.holds[cx][id] > 0 {
		return 0, false
	}
	for _, w := range old.windows[cx] {
		if w.Unsupported || w.Start > old.issue || forecastWallSecond(w.End, offset) <= epoch {
			continue
		}
		for _, member := range w.IDs {
			if member == id {
				return q[0], true
			}
		}
	}
	return 0, false
}
