package native

import (
	"math"
	"testing"
)

// The median of the earlier of two independent timings with equal medians m and spreads s is
// m - 0.5449 s; the median of the later is m + 0.5449 s.
func TestMedianOfEarlierAndLater(t *testing.T) {
	const m, s = 1000.0, 60.0
	if got, want := medianOfEarlier(m, s, m, s), m-0.5449*s; math.Abs(got-want) > 0.05 {
		t.Fatalf("median of the earlier: %v, want %v", got, want)
	}
	if got, want := medianOfLater(m, s, m, s), m+0.5449*s; math.Abs(got-want) > 0.05 {
		t.Fatalf("median of the later: %v, want %v", got, want)
	}
	// Two timings far apart: the earlier and later medians are the medians themselves.
	if got := medianOfEarlier(m, 20, m+600, 20); math.Abs(got-m) > 0.01 {
		t.Fatalf("far apart, earlier: %v", got)
	}
	if got := medianOfLater(m, 20, m+600, 20); math.Abs(got-(m+600)) > 0.01 {
		t.Fatalf("far apart, later: %v", got)
	}
}

// A supported closure of two unobserved, unheld trains is shown from the median of the earlier
// closing to the median of the later release (CW-02, CW-05, CW-08). It never becomes shorter, a start
// within 30 s of the issue stays, an opening to a neighbour is not shortened below gatePairBoundGap,
// and held, observed or single-train closures do not move.
func TestWidenPairClosures(t *testing.T) {
	const now = 1800000000.0
	p := crossingGateParams("sydney", nil)
	input := func(ta, tb, spread float64) GateInput {
		q := func(m float64) Estimate { return Estimate{m, m - 1.28*spread, m + 1.28*spread} }
		return GateInput{Issue: now, Directions: map[string]string{"N1": "N", "S1": "S"},
			Forecasts: map[string]map[Key]Estimate{"N1": {{Code: "cx", Event: "sydney"}: q(ta)}, "S1": {{Code: "cx", Event: "sydney"}: q(tb)}}}
	}
	pair := func(ta, tb float64) GateWindow {
		return GateWindow{Start: math.Min(ta, tb) - p.lead, End: math.Max(ta, tb) + p.release, IDs: []string{"N1", "S1"}}
	}
	ta := now + 900
	shift := 0.5449 * 60
	in := input(ta, ta, 60)
	ws := []GateWindow{pair(ta, ta)}
	widenPairClosures(in, "sydney", ws, nil)
	if math.Abs(ws[0].Start-(ta-p.lead-shift)) > 0.1 || math.Abs(ws[0].End-(ta+p.release+shift)) > 0.1 {
		t.Fatalf("equal passages: want each end widened by %.1f s, got %+v", shift, ws[0])
	}
	ws = []GateWindow{pair(ta, ta+600)}
	widenPairClosures(input(ta, ta+600, 20), "sydney", ws, nil)
	if want := pair(ta, ta+600); math.Abs(ws[0].Start-want.Start) > 0.5 || math.Abs(ws[0].End-want.End) > 0.5 {
		t.Fatalf("passages far apart: boundaries must stay, got %+v want %+v", ws[0], want)
	}
	t.Run("neighbouring openings", func(t *testing.T) {
		in := input(ta, ta, 150) // widening about 82 s each way
		w := pair(ta, ta)
		ws := []GateWindow{{Start: w.Start - 400, End: w.Start - 300, IDs: []string{"A"}}, w, {Start: w.End + 100, End: w.End + 250, IDs: []string{"B"}}}
		widenPairClosures(in, "sydney", ws, nil)
		if ws[1].Start != ws[0].End+gatePairBoundGap {
			t.Fatalf("a 300 s opening keeps %v s: start %v, previous end %v", gatePairBoundGap, ws[1].Start, ws[0].End)
		}
		if ws[1].End != w.End {
			t.Fatalf("an opening already under %v s is not shortened: end %v, want %v", gatePairBoundGap, ws[1].End, w.End)
		}
	})
	t.Run("near the issue", func(t *testing.T) {
		in := input(ta, ta, 60)
		w := pair(ta, ta)
		w.Start = now + 20
		ws := []GateWindow{w}
		widenPairClosures(in, "sydney", ws, nil)
		if ws[0].Start != w.Start || ws[0].End <= w.End {
			t.Fatalf("a start within %v s stays and the end still widens: %+v from %+v", gatePairBoundNear, ws[0], w)
		}
		w.Start = now + 40
		ws = []GateWindow{w}
		widenPairClosures(in, "sydney", ws, nil)
		if ws[0].Start != now+gatePairBoundNear {
			t.Fatalf("a start never moves into the next %v s: %v", gatePairBoundNear, ws[0].Start-now)
		}
	})
	t.Run("unchanged", func(t *testing.T) {
		w := pair(ta, ta)
		for name, c := range map[string]struct {
			in   GateInput
			w    GateWindow
			held map[string]float64
		}{
			"held member":  {input(ta, ta, 60), w, map[string]float64{"S1": ta}},
			"single train": {input(ta, ta, 60), GateWindow{Start: w.Start, End: w.End, IDs: []string{"N1"}}, nil},
			"unavailable":  {input(ta, ta, 60), GateWindow{Start: w.Start, End: w.End, IDs: []string{"N1", "S1"}, Unsupported: true}, nil},
			"already over": {input(now-600, now-600, 60), pair(now-600, now-600), nil},
		} {
			ws := []GateWindow{c.w}
			widenPairClosures(c.in, "sydney", ws, c.held)
			if ws[0].Start != c.w.Start || ws[0].End != c.w.End {
				t.Fatalf("%s: boundaries moved: %+v from %+v", name, ws[0], c.w)
			}
		}
		// An observed closing trigger fixes the closure.
		lp := crossingGateParams("lansdowne", nil)
		in := input(ta, ta, 60)
		in.Forecasts = map[string]map[Key]Estimate{
			"N1": {{Code: "cx", Event: "lansdowne"}: in.Forecasts["N1"][Key{Code: "cx", Event: "sydney"}]},
			"S1": {{Code: "cx", Event: "lansdowne"}: in.Forecasts["S1"][Key{Code: "cx", Event: "sydney"}]},
		}
		trigger, ok := gateTrigger("lansdowne", "S")
		if !ok {
			t.Fatal("fixture: Lansdowne southbound has a closing trigger")
		}
		in.Stamps = map[string]map[Key]float64{"S1": {trigger: now - 10}}
		lw := GateWindow{Start: ta - lp.lead, End: ta + lp.release, IDs: []string{"N1", "S1"}}
		ws := []GateWindow{lw}
		widenPairClosures(in, "lansdowne", ws, nil)
		if ws[0].Start != lw.Start || ws[0].End != lw.End {
			t.Fatalf("observed trigger: boundaries moved: %+v from %+v", ws[0], lw)
		}
	})
}
