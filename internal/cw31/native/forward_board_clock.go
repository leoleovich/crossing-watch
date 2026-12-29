package native

import (
	"maps"
	"math"
	"strings"
)

// A fresh board can explicitly report a later event when publication of
// the earlier movement was delayed. Its new source clock is not negative
// evidence that the earlier event is still the latest position.
type forwardBoardTrial struct {
	anchor Anchor
	clock  float64
}
type forwardBoardFit struct {
	clocks    map[string]forwardBoardTrial
	estimates map[string]map[Key]Estimate
	exits     map[string]nearExitEstimate
}

type forwardBoardContext struct {
	key, previous Key
	upper, prior  float64
}

// No route lookup, anchor selection, marker forecast or board scan unless
// there is a recent forward departure bound for the currently stated position.
func (d *Day) forwardBoardPreflight(n float64, id string) (forwardBoardContext, bool) {
	var none forwardBoardContext
	bounds := d.same.bound[id]
	if len(bounds) == 0 || len(d.State.Boards) < 2 {
		return none, false
	}
	latest := d.State.Boards[len(d.State.Boards)-1].Rows[id]
	soft := firstNonzero(latest.Latest, n)
	recent := false
	for i := len(bounds) - 1; i >= 0; i-- {
		b := bounds[i]
		if n-b.at > 120 {
			break
		}
		if b.at <= n && b.hi <= soft && b.k.Event == "D" {
			recent = true
			break
		}
	}
	if !recent {
		return none, false
	}
	current := latest.LatestLocation
	if current.SourceTime <= 0 || current.SourceTime > n || n-current.SourceTime > 45 {
		return none, false
	}
	phase, name, _ := strings.Cut(current.LastLocation, " ")
	if phase != "Departed" {
		return none, false
	}
	k := Key{Code: d.names[name], Event: "D"}
	upper := 0.0
	for i := len(bounds) - 1; i >= 0; i-- {
		b := bounds[i]
		if n-b.at > 120 {
			break
		}
		if b.at <= n && b.k == k && b.hi <= soft {
			upper = math.Max(upper, b.hi)
		}
	}
	if upper == 0 {
		return none, false
	}
	for i := len(d.State.Boards) - 2; i >= 0; i-- {
		b := d.State.Boards[i]
		if n-b.At > 120 {
			break
		}
		row := b.Rows[id].LatestLocation
		if row.SourceTime <= 0 || row.SourceTime > b.At || row.LastLocation == current.LastLocation {
			continue
		}
		prevPhase, prevName, _ := strings.Cut(row.LastLocation, " ")
		ev := "D"
		if prevPhase == "Arrived" {
			ev = "A"
		} else if prevPhase != "Departed" {
			return none, false
		}
		prior := row.SourceTime
		if prior <= 0 || n-prior > 120 || prior >= soft {
			return none, false
		}
		return forwardBoardContext{k, Key{Code: d.names[prevName], Event: ev}, upper, prior}, true
	}
	return none, false
}

func (d *Day) forwardObservationClock(n float64, id string, anchor Anchor) (forwardBoardTrial, Key, float64, bool) {
	c, ok := d.forwardBoardPreflight(n, id)
	if !ok {
		return forwardBoardTrial{}, Key{}, 0, false
	}
	return d.forwardMarker(n, id, anchor, c)
}
func (d *Day) forwardMarker(n float64, id string, anchor Anchor, c forwardBoardContext) (forwardBoardTrial, Key, float64, bool) {
	var none forwardBoardTrial
	if c.previous != (Key{Code: anchor.Code, Event: anchor.Event}) || c.prior < anchor.Time || c.upper < anchor.Time {
		return none, Key{}, 0, false
	}
	seq := d.seqOf(id)
	ap := eventPosition(seq, Key{Code: anchor.Code, Event: anchor.Event})
	p := eventPosition(seq, c.key)
	if ap < 0 || p <= ap || p/2+1 >= len(seq) {
		return none, Key{}, 0, false
	}
	after := seq[p/2+1]
	want, ok := d.freshDepartureArrival(Train{Boards: d.issueBoards[id]}, c.key.Code, after, n)
	if !ok || want < n || want > n+300 {
		return none, Key{}, 0, false
	}
	return forwardBoardTrial{anchor, c.prior}, Key{Code: after, Event: "A"}, want, true
}

// Build the alternative from the original individual trajectories, recomputing
// only trains with an independently corroborated marker. Shared headway is
// then applied exactly once, to the full alternative route.
func (d *Day) makeForwardBoardFit(n float64, raw map[string]map[Key]Estimate, progress map[string]float64, stock bool) *forwardBoardFit {
	if !d.forwardProbe || len(d.same.bound) == 0 {
		return nil
	}
	var fit *forwardBoardFit
	for _, id := range d.State.ActiveIDs {
		context, eligible := d.forwardBoardPreflight(n, id)
		if !eligible {
			continue
		}
		accepted := d.coordinateAnchorEnabled[id]
		if stock {
			d.coordinateAnchorEnabled[id] = false
		}
		anchor, ok := d.anchor(id, n)
		if !ok {
			d.coordinateAnchorEnabled[id] = accepted
			continue
		}
		trial, key, want, ok := d.forwardMarker(n, id, anchor, context)
		if !ok {
			d.coordinateAnchorEnabled[id] = accepted
			continue
		}
		original, _ := d.trainForecast(n, id, []Key{key})
		a, aok := original[key]
		if !aok || !finite(a[0]) || math.Abs(a[0]-want) <= 1 {
			d.coordinateAnchorEnabled[id] = accepted
			continue
		}
		d.forwardClocks = map[string]forwardBoardTrial{id: trial}
		candidate, _ := d.trainForecast(n, id, []Key{key})
		b, bok := candidate[key]
		if bok && finite(b[0]) && b[0] > n && math.Abs(b[0]-want) <= 60 && math.Abs(b[0]-want)+1 < math.Abs(a[0]-want) {
			fc, _ := d.trainForecast(n, id, nil)
			if len(fc) > 0 {
				if fit == nil {
					fit = &forwardBoardFit{map[string]forwardBoardTrial{}, maps.Clone(raw), map[string]nearExitEstimate{}}
				}
				fit.clocks[id] = trial
				fit.estimates[id] = fc
				if anchor.Event == "A" && trainKind(serviceCode(id)) == "DART" {
					if cx, ok := nearExitCrossing(anchor.Code, d.State.Meta[id].Direction); ok {
						if q, ok := fc[Key{Code: "cx", Event: cx}]; ok && finite(q[0]) {
							fit.exits[id] = nearExitEstimate{anchor.Code, n, anchor.Time, q[0] - 1}
						}
					}
				}
			}
		}
		d.forwardClocks = nil
		d.coordinateAnchorEnabled[id] = accepted
	}
	if fit == nil {
		return nil
	}
	for id, fc := range fit.estimates {
		if _, changed := fit.clocks[id]; !changed {
			fit.estimates[id] = maps.Clone(fc)
		}
	}
	d.applyIssueHeadway(n, fit.estimates, progress)
	return fit
}
