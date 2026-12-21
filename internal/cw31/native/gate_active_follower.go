package native

import (
	"math"

	"crossingwatch/internal/corridor"
)

// Once the earlier train has passed and its modeled release has elapsed,
// a historical sub-minimum opening need not hide the approaching train's
// independently observed trigger. Recover only its already-active estimate.
// No prior opening, extra train or change to the route solver is inferred.
func recoverActiveOpposingFollower(in GateInput, raw map[string][]GateWindow, held gateTimes, trains map[string]Train) {
	for _, cx := range CrossingOrder {
		params := crossingGateParams(cx, in.Over)
		for i, w := range raw[cx] {
			if !w.Unsupported || w.Reason != gateReasonUnderMinimum || len(w.IDs) != 2 || w.End <= in.Issue {
				continue
			}
			a, b := w.IDs[0], w.IDs[1]
			if trains[a].Kind != "DART" || trains[b].Kind != "DART" {
				continue
			}
			d1, d2 := in.Directions[a], in.Directions[b]
			if !validGateDirection(d1) || !validGateDirection(d2) || d1 == d2 {
				continue
			}
			st := in.Stamps[a]
			codes := make([]string, 0, len(st))
			for k := range st {
				codes = append(codes, k.Code)
			}
			u, v, bracket := corridor.Bracket(d1, CX[cx], codes)
			depart, arrive := st[Key{Code: u, Event: "D"}], st[Key{Code: v, Event: "A"}]
			if !bracket || depart <= 0 || arrive < depart || arrive-depart > 180 || arrive > in.Issue {
				continue
			}
			passage, seen := VisiblePassage(d1, cx, st)
			if !seen {
				continue
			}
			release := passage + params.release
			if release > in.Issue {
				continue
			}
			if _, passed := VisiblePassage(d2, cx, in.Stamps[b]); passed {
				continue
			}
			key, trigger := gateTrigger(cx, d2)
			signal := in.Stamps[b][key]
			if !trigger || signal <= 0 || signal > in.Issue {
				continue
			}
			start := signal + triggerOffset(d2, params)
			eta := in.Forecasts[b][Key{Code: "cx", Event: cx}][0]
			if h := held[cx][b]; h > 0 {
				eta = h
			}
			if !finite(eta) || eta <= in.Issue || eta > in.Issue+90 ||
				start <= release || start-release >= gateMinOpen || start > in.Issue ||
				eta-start < gateMinLead || eta-start > gateMaxLead ||
				math.Abs(w.End-(eta+params.release)) > 1e-6 ||
				(i > 0 && start-raw[cx][i-1].End < gateMinOpen) {
				continue
			}
			raw[cx][i] = GateWindow{Start: start, End: w.End, IDs: []string{b}}
		}
	}
}
