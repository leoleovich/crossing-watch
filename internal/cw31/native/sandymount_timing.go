package native

import (
	"math"
	"strings"
)

// Research only: compare an upstream departure-based start after grouping.
func trySandymountDepartureStart(in GateInput, ws []GateWindow) {
	for i := range ws {
		w := &ws[i]
		if w.Unsupported || len(w.IDs) != 1 || w.Start >= in.Issue+600 || w.End <= in.Issue {
			continue
		}
		id := w.IDs[0]
		if in.Directions[id] != "N" || !strings.HasPrefix(id, "E") {
			continue
		}
		if i > 0 && w.Start-ws[i-1].End < 60 || i+1 < len(ws) && ws[i+1].Start-w.End < 60 {
			continue
		}
		stamps := in.Stamps[id]
		if _, seen := VisiblePassage("N", "sandymount", stamps); seen {
			continue
		}
		dep := stamps[Key{"SIDNY", "D"}]
		if dep == 0 {
			dep = in.Forecasts[id][Key{"SIDNY", "D"}][0]
		}
		eta := in.Forecasts[id][Key{"cx", "sandymount"}][0]
		if dep == 0 || eta <= in.Issue || dep >= eta || w.End < eta {
			continue
		}
		start := math.Max(w.Start-25, math.Min(w.Start+25, math.Min(dep-15, eta-60)))
		if start > 0 && (i == 0 || start-ws[i-1].End >= 20) {
			w.Start = start
		}
	}
}
