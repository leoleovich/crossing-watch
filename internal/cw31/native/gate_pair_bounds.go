package native

import "math"

// Two-train closure boundaries (CW-02, CW-05, CW-08). A supported closure shared by two trains runs
// from the earlier first amber to the later fully-open. When both passages are uncertain, the median
// of the earlier of two timings comes before the earlier of the two medians, and the median of the
// later comes after the later median: with equal medians and spreads, by about 0.55 spreads each way.
// The solved boundaries are the earlier and later medians, so they show the shared closure starting
// too late and ending too early at even odds. The shared closure is widened by that difference.
//
// Only a closure of two unobserved, unheld trains moves; a start already within 30 s of the issue
// stays, and never moves into that time; and an opening to a neighbouring closure is never shortened
// below gatePairBoundGap (an opening that is already shorter is left as it is). A closure never
// becomes shorter, and train passages, membership and grouping do not change.
const (
	gatePairBoundGap  = 240.0 // s: least opening kept to a neighbouring closure
	gatePairBoundNear = 30.0  // s: a start this close to the issue stays where it is
)

// gateSpread is the timing spread the solver gives a passage estimate (p10..p90 as a normal spread).
func gateSpread(q Estimate) float64 { return math.Max(5, (q[2]-q[1])/2.56) }

func normalCDF(x float64) float64 { return 0.5 * (1 + math.Erf(x/math.Sqrt2)) }

// medianOfEarlier is the median of the earlier of two independent normal timings.
func medianOfEarlier(ma, sa, mb, sb float64) float64 {
	lo, hi := math.Min(ma, mb)-4*math.Max(sa, sb), math.Min(ma, mb)
	for range 60 {
		m := (lo + hi) / 2
		if (1-normalCDF((m-ma)/sa))*(1-normalCDF((m-mb)/sb)) > 0.5 {
			lo = m
		} else {
			hi = m
		}
	}
	return (lo + hi) / 2
}

// medianOfLater is the median of the later of two independent normal timings.
func medianOfLater(ma, sa, mb, sb float64) float64 {
	lo, hi := math.Max(ma, mb), math.Max(ma, mb)+4*math.Max(sa, sb)
	for range 60 {
		m := (lo + hi) / 2
		if normalCDF((m-ma)/sa)*normalCDF((m-mb)/sb) < 0.5 {
			lo = m
		} else {
			hi = m
		}
	}
	return (lo + hi) / 2
}

// widenPairClosures applies the two-train boundary rule to one crossing's solved windows, in order.
func widenPairClosures(in GateInput, cx string, ws []GateWindow, held map[string]float64) {
	k := Key{Code: "cx", Event: cx}
	for i := range ws {
		w := &ws[i]
		if w.Unsupported || len(w.IDs) != 2 || w.End <= in.Issue {
			continue
		}
		var t, s [2]float64
		ok := true
		for j, id := range w.IDs {
			q, has := in.Forecasts[id][k]
			_, seen := VisiblePassage(in.Directions[id], cx, in.Stamps[id])
			trigger, hasTrigger := gateTrigger(cx, in.Directions[id])
			if held[id] > 0 || seen || (hasTrigger && in.Stamps[id][trigger] > 0) || !has || q[0] == 0 {
				ok = false
				break
			}
			t[j], s[j] = q[0], gateSpread(q)
		}
		if !ok {
			continue
		}
		if early := math.Min(t[0], t[1]) - medianOfEarlier(t[0], s[0], t[1], s[1]); early > 0 && w.Start > in.Issue+gatePairBoundNear {
			start := math.Max(w.Start-early, in.Issue+gatePairBoundNear)
			if i > 0 {
				start = math.Max(start, ws[i-1].End+math.Min(gatePairBoundGap, w.Start-ws[i-1].End))
			}
			w.Start = math.Min(w.Start, start)
		}
		if late := medianOfLater(t[0], s[0], t[1], s[1]) - math.Max(t[0], t[1]); late > 0 {
			end := w.End + late
			if i+1 < len(ws) {
				end = math.Min(end, ws[i+1].Start-math.Min(gatePairBoundGap, ws[i+1].Start-w.End))
			}
			w.End = math.Max(w.End, end)
		}
	}
}
