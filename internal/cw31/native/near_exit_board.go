package native

import "math"

// A station timing reference is not a crossing detector. For a crossing close
// to the platform exit the previous arrival-based passage estimate is a useful
// prior for the next board departure transition.
const nearExitDistanceKM = 0.03

type nearExitEstimate struct {
	station                   string
	issue, arrival, departure float64
}
type nearExitBoardKey struct {
	id, station string
	source      float64
}

func nearExitCrossing(station, direction string) (string, bool) {
	km, ok := ST[station]
	if !ok || (direction != "N" && direction != "S") {
		return "", false
	}
	sign := 1.0
	if direction == "N" {
		sign = -1
	}
	for _, cx := range gateRoute(direction) {
		gap := (CX[cx] - km) * sign
		if gap > 0 && gap <= nearExitDistanceKM {
			return cx, true
		}
	}
	return "", false
}

// Fuse the previous issue's arrival-based forecast with the newly reported
// departure. This only adjusts the inferred board anchor, never actual stamps.
// Retain the fused anchor for that board transition so rebuilding the day's
// history cannot change the past with information received later.
func (d *Day) inferredBoardEventTime(id string, key Key, issue, source float64) float64 {
	const defaultLag = 32.0
	initial := source - defaultLag
	if key.Event != "D" || trainKind(serviceCode(id)) != "DART" {
		return initial
	}
	if _, ok := nearExitCrossing(key.Code, d.State.Meta[id].Direction); !ok {
		return initial
	}
	k := nearExitBoardKey{id, key.Code, source}
	if t, ok := d.nearExitCorrections[k]; ok {
		return t
	}
	p, ok := d.nearExitPrior[id]
	if !ok || p.station != key.Code || issue <= p.issue || issue-p.issue > 100 || source > issue+1 || source < issue-90 {
		return initial
	}
	upper := source - 6
	if upper < p.arrival {
		return initial
	}
	t := math.Max(initial, math.Max(p.arrival, math.Min(upper, .5*(initial+p.departure))))
	if d.nearExitCorrections == nil {
		d.nearExitCorrections = map[nearExitBoardKey]float64{}
	}
	d.nearExitCorrections[k] = t
	return t
}
