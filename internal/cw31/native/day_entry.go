package native

import (
	"math"
	"sort"
	"strings"
)

// useEntryEstimate is switched off only by tests that compare against the origin estimate.
var useEntryEstimate = true

const (
	entryLatenessWindow = 3600.0 // s: same-direction lateness recorded at the entry station this recently
	entryQueueWindow    = 7200.0 // s: trains scheduled this much earlier at the entry can be queued ahead
)

type entryEst struct {
	t       float64
	entry   string
	ok      bool
	sched   float64 // scheduled time at the entry
	placed  bool    // placed by this estimate (an unseen train); otherwise recorded or anchored
	lazy    bool    // anchored outside the corridor: forecast only if a placed train queues behind it
	route   string  // service direction and route, for matching a prior estimate
	carried bool
}

// entryStation is the first station on the route that the app observes (a corridor
// station) and its scheduled arrival there.
func (d *Day) entryStation(id string, seq []string) (string, float64) {
	for _, c := range seq {
		if _, onCorridor := ST[c]; onCorridor {
			s := d.sched(id, c)
			if t := firstNonzero(s[0], s[1]); t != 0 {
				return c, t
			}
		}
	}
	return "", 0
}

// entryEstimate places a DART that has no movement evidence yet, whose route starts outside
// the observed corridor and that is due to have left its origin. The app sees no stamps before
// the corridor, so the only evidence is that the train has not been recorded at its entry
// station; without this the origin estimate restarts the whole trip at the issue time.
// If station boards are reporting same-direction DARTs before the corridor today, its silence
// means it has most likely not left, and the origin estimate is kept.
// Otherwise (for example a feed outage before the corridor) it is placed at the entry on
// schedule; if already overdue, at the median lateness of same-direction trains recorded there
// in the last hour that were at least as late, and if none were, nothing supports a late
// running train and the origin estimate is kept. Trains cannot overtake: the result is no
// earlier than the train scheduled ahead at the entry (recorded or estimated) plus the minimum
// headway at the first crossing. Long-distance services keep the origin estimate. Results are
// memoised per issue.
func (d *Day) entryEstimate(n float64, id string) (float64, string, bool) {
	if d.entryMemoAt != n || d.entryMemo == nil {
		d.entryMemo, d.entryMemoAt = d.entryEstimates(n), n
	}
	e := d.entryMemo[id]
	return e.t, e.entry, e.ok && e.placed
}

// entryEstimates computes every active train's entry estimate for issue n, then applies the
// no-overtaking queue per direction and entry station in timetable order: an unseen train is
// no earlier than the minimum headway after the latest train scheduled ahead of it there
// (within entryQueueWindow). Trains with recorded or anchored entry times are not moved.
func (d *Day) entryEstimates(n float64) map[string]entryEst {
	out := make(map[string]entryEst, len(d.State.ActiveIDs))
	groups := make(map[[2]string][]string)
	for _, id := range d.State.ActiveIDs {
		e := d.entryBase(n, id)
		out[id] = e
		if e.ok {
			k := [2]string{d.State.Meta[id].Direction, e.entry}
			groups[k] = append(groups[k], id)
		}
	}
	for k, ids := range groups {
		sort.SliceStable(ids, func(i, j int) bool {
			if out[ids[i]].sched != out[ids[j]].sched {
				return out[ids[i]].sched < out[ids[j]].sched
			}
			return ids[i] < ids[j]
		})
		h := crossingProfileFor(CrossingOrder[0]).headway[1]
		if k[0] == "N" {
			h = crossingProfileFor(CrossingOrder[len(CrossingOrder)-1]).headway[0]
		}
		for i, id := range ids {
			e := out[id]
			if !e.placed {
				continue
			}
			for _, prev := range ids[:i] {
				p := out[prev]
				if !p.ok || p.sched >= e.sched || p.sched < e.sched-entryQueueWindow {
					continue
				}
				if p.lazy { // its own forecast of the entry arrival, computed once
					ek := Key{Code: p.entry, Event: "A"}
					fc, _ := d.trainForecast(n, prev, []Key{ek})
					q, has := fc[ek]
					p.t, p.ok, p.lazy = q[0], has, false
					out[prev] = p
					if !has {
						continue
					}
				}
				e.t = math.Max(e.t, p.t+h)
			}
			out[id] = e
		}
	}
	return out
}

// entryBase is one train's entry time before the queue: recorded at the entry, forecast from
// an anchor outside the corridor, or (for an unseen DART due to have left its origin) placed.
func (d *Day) entryBase(n float64, id string) entryEst {
	dn := d.State.Meta[id].Direction
	seq := d.seqOf(id)
	if (dn != "N" && dn != "S") || len(seq) == 0 {
		return entryEst{}
	}
	entry, se := d.entryStation(id, seq)
	if entry == "" || entry == seq[0] {
		return entryEst{}
	}
	if a, has := d.anchor(id, n); has {
		// Already anchored: its recorded entry time, or its own forecast of the entry
		// arrival while it is still outside the corridor. Used only to queue trains behind.
		if _, onCorridor := ST[a.Code]; onCorridor {
			var at float64
			for _, ev := range [2]string{"A", "D"} {
				for _, s := range d.State.Stamps[id][Key{Code: entry, Event: ev}] {
					if s.At <= n {
						at = s.Time
					}
				}
			}
			if at == 0 {
				return entryEst{}
			}
			return entryEst{t: at, entry: entry, ok: true, sched: se}
		}
		return entryEst{entry: entry, ok: true, sched: se, lazy: true}
	}
	if dn != "S" {
		return entryEst{} // the missing-train behavior has been validated southbound only
	}
	if trainKind(serviceCode(id)) != "DART" {
		return entryEst{} // long-distance trains run for hours unobserved: on schedule at the entry is not a safe assumption
	}
	if !d.originDue(id, seq, n) {
		return entryEst{} // not yet due to leave its origin: the origin estimate already applies
	}
	routeKey := dn + ":" + strings.Join(seq, ",")
	outside := d.boardsReportOutside(id, dn, n)
	if prior, ok := d.lastEntries[id]; ok && prior.placed &&
		prior.entry == entry && prior.sched == se && prior.route == routeKey &&
		(prior.carried || outside) {
		// Reports about other services cannot restart this one at its origin.
		// Its route and schedule still match, and it has no own movement anchor.
		// Keep the entry clock after it passes; elapsed windows expire normally.
		prior.carried = true
		return prior
	}
	if outside {
		return entryEst{}
	}
	need := n - se - 30
	late := math.Max(need, 0)
	if need > 0 {
		var v []float64
		for _, x := range d.recentEntryLateness(id, dn, entry, n) {
			if x >= need {
				v = append(v, x)
			}
		}
		if len(v) == 0 {
			return entryEst{}
		}
		sort.Float64s(v)
		late = v[len(v)/2]
	}
	return entryEst{t: math.Max(se+late, n), entry: entry, ok: true, sched: se, placed: true, route: routeKey}
}

// recentEntryLateness: lateness of other same-direction trains recorded at station c
// (exact stamps known at issue n) within the last entryLatenessWindow.
func (d *Day) recentEntryLateness(id, dn, c string, n float64) []float64 {
	var out []float64
	for _, other := range d.State.StampIDs {
		if other == id || d.State.Meta[other].Direction != dn {
			continue
		}
		s := d.sched(other, c)
		for i, ev := range [2]string{"A", "D"} {
			ref := firstNonzero(s[i], s[1-i])
			if ref == 0 {
				continue
			}
			var t float64
			for _, st := range d.State.Stamps[other][Key{Code: c, Event: ev}] {
				if st.At <= n {
					t = st.Time
				}
			}
			if t != 0 && t >= n-entryLatenessWindow {
				out = append(out, t-ref)
				break
			}
		}
	}
	return out
}
