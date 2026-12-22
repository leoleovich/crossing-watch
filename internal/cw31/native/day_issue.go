package native

import (
	"sort"
)

func (d *Day) IssueForecast(n float64) map[string]map[Key]Estimate {
	d.RebuildSameDay()
	out := make(map[string]map[Key]Estimate, len(d.State.ActiveIDs))
	progress := make(map[string]float64, len(d.State.ActiveIDs))
	nextExitPrior := make(map[string]nearExitEstimate)
	for _, id := range d.State.ActiveIDs {
		fc, src := d.trainForecast(n, id, nil)
		out[id] = fc
		if a, ok := d.anchor(id, n); ok && a.Event == "A" && trainKind(serviceCode(id)) == "DART" {
			if cx, ok := nearExitCrossing(a.Code, d.State.Meta[id].Direction); ok {
				if q, ok := fc[Key{Code: "cx", Event: cx}]; ok && finite(q[0]) {
					nextExitPrior[id] = nearExitEstimate{a.Code, n, a.Time, q[0] - 1}
				}
			}
		}
		if len(fc) == 0 || src != "event" {
			continue
		}
		if a, ok := d.anchor(id, n); ok {
			if km, onCorridor := ST[a.Code]; onCorridor {
				sign := 1.0
				if d.State.Meta[id].Direction == "N" {
					sign = -1
				}
				if a.Event == "D" {
					km += 0.05 * sign
				}
				progress[id] = km * sign
			}
		}
	}
	type item struct {
		id string
		t  float64
	}
	for _, cx := range CrossingOrder {
		key := Key{Code: "cx", Event: cx}
		for i, dn := range [2]string{"N", "S"} {
			var known []item
			for _, id := range d.State.ActiveIDs {
				if d.State.Meta[id].Direction != dn {
					continue
				}
				if _, hasPosition := progress[id]; !hasPosition {
					continue
				}
				if q, ok := out[id][key]; ok && q[0] >= n-120 {
					known = append(known, item{id, q[0]})
				}
			}
			// Equal progress (the same last station event, for example two trains at Connolly)
			// does not say which leaves first, and neither does the alphabetical train ID order the
			// list is kept in (it put every A or D service ahead of an E-coded DART).
			// Their own forecasts order them, so a train waiting for its timetable does not
			// hold back one that leaves before it, while the pair still keeps the headway.
			sort.SliceStable(known, func(i, j int) bool {
				pi, pj := progress[known[i].id], progress[known[j].id]
				if pi == pj {
					return known[i].t < known[j].t
				}
				return pi > pj
			})
			h := crossingProfileFor(cx).headway[i]
			for j := 1; j < len(known); j++ {
				a, b := known[j-1], &known[j]
				if b.t < a.t+h && b.t-n <= 720 {
					b.t = a.t + h
					fc := out[b.id]
					q := fc[key]
					delta := b.t - q[0]
					q[0], q[1], q[2] = b.t, q[1]+delta, q[2]+delta
					fc[key] = q
				}
			}
		}
	}
	d.lastEntries = d.entryMemo
	d.nearExitPrior = nextExitPrior
	return out
}
