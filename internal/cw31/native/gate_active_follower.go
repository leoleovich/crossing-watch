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
			passage, seen := confirmedBracketPassage(d1, cx, in.Stamps[a], in.Issue)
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

// confirmedBracketPassage requires both movement endpoints to be visible and
// reasonably close before using their interpolation in a recovery decision.
func confirmedBracketPassage(dir, cx string, stamps map[Key]float64, issue float64) (float64, bool) {
	codes := make([]string, 0, len(stamps))
	for k := range stamps {
		codes = append(codes, k.Code)
	}
	a, b, ok := corridor.Bracket(dir, CX[cx], codes)
	d, ar := stamps[Key{Code: a, Event: "D"}], stamps[Key{Code: b, Event: "A"}]
	if !ok || d <= 0 || ar < d || ar-d > 180 || ar > issue {
		return 0, false
	}
	return VisiblePassage(dir, cx, stamps)
}

// recoverMarkerFollower recovers an independently supported active closure
// when the route lock comes from a downstream approach marker and the prior
// candidate trains have already cleared. No passage or trigger is moved.
func recoverMarkerFollower(in GateInput, raw map[string][]GateWindow, held gateTimes, trains map[string]Train) {
	for _, cx := range CrossingOrder {
		params := crossingGateParams(cx, in.Over)
		profile := crossingProfileFor(cx)
		for i, w := range raw[cx] {
			if !w.Unsupported || w.Reason != gateReasonRouteLocked || len(w.IDs) < 2 || len(w.IDs) > 3 || w.End <= in.Issue {
				continue
			}
			last := w.IDs[len(w.IDs)-1]
			dirLast := in.Directions[last]
			rule, ok := profile.closingPolicyFor(dirLast, trains[last].Kind)
			if !ok || rule.marker.boardStatus != "" || rule.futureOnly || trains[last].Kind != "DART" || profile.direction[dirLast].rear.applies(last) {
				continue
			}
			stamp := in.Stamps[last][rule.marker.key]
			if stamp <= 0 || stamp > in.Issue {
				continue
			}
			if _, seen := VisiblePassage(in.Directions[last], cx, in.Stamps[last]); seen {
				continue
			}
			eta := in.Forecasts[last][Key{Code: "cx", Event: cx}][0]
			if h := held[cx][last]; h > 0 {
				eta = h
			}
			if !finite(eta) || eta <= in.Issue || eta > in.Issue+90 || math.Abs(w.End-(eta+params.release)) > 1e-6 {
				continue
			}
			nominal := eta - params.lead
			start := rule.boundStart(nominal, stamp+rule.marker.offset, eta, in.Forecasts[last][Key{Code: "cx", Event: cx}][1])
			if start > in.Issue || eta-start < gateMinLead || (i > 0 && start-raw[cx][i-1].End < gateMinOpen) {
				continue
			}
			releases := 0.0
			dirs := map[string]bool{}
			valid := true
			for _, id := range w.IDs[:len(w.IDs)-1] {
				dir := in.Directions[id]
				stamps := in.Stamps[id]
				if trains[id].Kind != "DART" || !validGateDirection(dir) || dirs[dir] || profile.direction[dir].rear.applies(id) {
					valid = false
					break
				}
				dirs[dir] = true
				pass, seen := confirmedBracketPassage(dir, cx, stamps, in.Issue)
				if !seen {
					valid = false
					break
				}
				releases = math.Max(releases, pass+params.release)
			}
			if !valid || releases > in.Issue || start-releases < gateMinOpen {
				continue
			}
			raw[cx][i] = GateWindow{Start: start, End: w.End, IDs: []string{last}}
		}
	}
}
