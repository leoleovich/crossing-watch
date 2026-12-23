package native

import (
	"maps"
	"math"
	"strings"

	"crossingwatch/internal/corridor"
)

type expiredApproach struct {
	id, crossing string
	eta          float64
}

// A corroborated, fresh board departure may still lack its actual movement
// timestamp. If the current train report and adjacent station arrival
// corroborate that approach, use the next station board's estimate and the
// existing trajectory's remaining running time to reconsider an expired
// passage. Never derive a passage timestamp from the current polling time.
func (d *Day) expiredApproachCandidates(in GateInput, raw map[string][]GateWindow, held gateTimes, trains map[string]Train, epoch int64) []expiredApproach {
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
			if !ok || !finite(q[0]) || q[0]+params.release > in.Issue || in.Issue-q[0] > 120 {
				continue
			}
			if h := held[cx][id]; h > 0 && h+params.release > in.Issue {
				continue
			}
			active := false
			for _, w := range raw[cx] {
				if w.End <= in.Issue {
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
			if arr <= 0 || arr > in.Issue || in.Issue-arr > 300 {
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
			if eta <= q[0] || eta-q[0] > 120 || eta+params.release <= in.Issue || eta > in.Issue+90 ||
				eta-(ev+triggerOffset(dn, params)) < gateMinLead || eta-(ev+triggerOffset(dn, params)) > gateMaxLead {
				continue
			}
			out = append(out, expiredApproach{id, cx, eta})
		}
	}
	return out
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

func (r expiredApproach) recovered(raw map[string][]GateWindow, issue float64) bool {
	for _, w := range raw[r.crossing] {
		if w.Unsupported || w.Start > issue || w.End <= issue {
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
