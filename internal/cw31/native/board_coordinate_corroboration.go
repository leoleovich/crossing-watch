package native

import "math"

// A corrected inferred departure clock can be better on average yet
// worsen a road forecast. Require independent issue-visible downstream
// board agreement before using it as this train's anchor. Persist that
// one decision for this specific board event; later changes do not
// retroactively revise the selected clock or reset the train's progress.
type coordinateAnchorDecision struct {
	Station, Direction string
	Receipt            float64
	Accepted           bool
}

func (d *Day) chooseCoordinateDeparture(n float64, id string) {
	a, ok := d.anchor(id, n)
	if !ok || a.Event != "D" || d.same == nil {
		return
	}
	key := Key{Code: a.Code, Event: a.Event}
	stamps := d.same.ev[id][key]
	receipt := 0.0
	for i := len(stamps) - 1; i >= 0; i-- {
		if stamps[i].At <= n && stamps[i].Time == a.Time {
			receipt = stamps[i].At
			break
		}
	}
	if receipt == 0 {
		return
	}
	if _, ok := d.same.positionAnchor[coordinateAnchorKey{id, key, receipt}]; !ok {
		return
	}
	dir := d.State.Meta[id].Direction
	if old, ok := d.State.CoordinateDecisions[id]; ok && old.Station == key.Code && old.Direction == dir && old.Receipt == receipt {
		d.coordinateAnchorEnabled[id] = old.Accepted
		return
	}
	if d.State.CoordinateDecisions == nil {
		d.State.CoordinateDecisions = map[string]coordinateAnchorDecision{}
	}
	decision := coordinateAnchorDecision{Station: key.Code, Direction: dir, Receipt: receipt}
	d.State.CoordinateDecisions[id] = decision
	if receipt != n {
		return
	}
	seq := d.seqOf(id)
	i := eventPosition(seq, key) / 2
	if i < 0 || i+1 >= len(seq) || seq[i] != key.Code {
		return
	}
	after := seq[i+1]
	if _, ok := ST[after]; !ok {
		return
	}
	want, ok := d.freshDepartureArrival(Train{Boards: d.issueBoards[id]}, key.Code, after, n)
	if !ok || want < n || want > n+300 {
		return
	}
	target := Key{Code: after, Event: "A"}
	q, r := d.trainForecast(n, id, []Key{target})
	stock, has := q[target]
	if !has || r != "event" || !finite(stock[0]) {
		return
	}
	d.coordinateAnchorEnabled[id] = true
	trial, _ := d.trainForecast(n, id, []Key{target})
	cand, has := trial[target]
	pass := has && finite(cand[0]) && math.Abs(cand[0]-want)+1 < math.Abs(stock[0]-want)
	d.coordinateAnchorEnabled[id] = pass
	decision.Accepted = pass
	d.State.CoordinateDecisions[id] = decision
}
