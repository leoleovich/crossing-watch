package native

import (
	"math"
	"strings"
)

func trySandymountSouthBoardStart(issue float64, offset int, ws []GateWindow, trains map[string]Train) {
	for i := range ws {
		w := &ws[i]
		if w.Unsupported || len(w.IDs) != 1 || w.Start <= issue || w.Start > issue+180 {
			continue
		}
		t := trains[w.IDs[0]]
		if t.Direction != "S" || !strings.EqualFold(t.Kind, "dart") {
			continue
		}
		latest := 0.0
		start := w.Start
		for _, b := range t.Boards {
			seen := float64(b.Seen) + float64(offset)
			at := float64(b.ExpectedArrival) + float64(offset)
			if b.Station != "LDWNE" || !strings.EqualFold(strings.TrimSpace(b.LastLocation), "Departed Grand Canal Dock") ||
				b.Seen <= 0 || seen > issue || issue-seen > 45 || seen <= latest || b.ExpectedArrival <= 0 || at < issue || at >= w.Start {
				continue
			}
			latest = seen
			start = math.Max(w.Start-30, at)
		}
		// Never consume an opening or change membership.
		if i > 0 {
			start = math.Max(start, ws[i-1].End+gateMinOpen)
		}
		if start < w.Start {
			w.Start = start
		}
	}
}
