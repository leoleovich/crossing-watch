package native

import (
	"sort"
	"strings"
)

type lastClosing struct{ start, end, passage int64 }
type closingHistory struct {
	at      int64
	windows map[string]lastClosing
}

func closingMembers(ids []string) string {
	keys := append([]string(nil), ids...)
	sort.Strings(keys)
	return strings.Join(keys, "\x00")
}

// Ignore only a reopen introduced by a start refinement. Preserve stock revisions.
func (s closingHistory) protect(epoch int64, offset int, stock, trial []GateWindow, cross map[string]map[Key]Estimate, held map[string]float64, cx string) {
	if epoch <= s.at || epoch-s.at > 120 || len(stock) != len(trial) {
		return
	}
	now := float64(epoch) + float64(offset)
	for i, w := range trial {
		if len(w.IDs) == 0 || w.Unsupported || stock[i].Start > now || w.Start <= now || w.Start > now+120 {
			continue
		}
		prev, ok := s.windows[closingMembers(w.IDs)]
		if !ok || prev.start > s.at || prev.end <= epoch || prev.passage <= epoch {
			continue
		}
		future := true
		for _, id := range w.IDs {
			eta := cross[id][Key{Code: "cx", Event: cx}][0]
			if v, ok := held[id]; ok {
				eta = v
			}
			if eta <= now {
				future = false
				break
			}
		}
		if future {
			trial[i] = stock[i]
		}
	}
}
func makeClosingHistory(epoch int64, ws []Window) closingHistory {
	h := closingHistory{at: epoch, windows: make(map[string]lastClosing)}
	for _, w := range ws {
		if w.Unavailable || len(w.Members) == 0 {
			continue
		}
		ids := make([]string, 0, len(w.Members))
		passage := w.Members[0].ETA
		for _, t := range w.Members {
			ids = append(ids, t.ID)
			if t.ETA < passage {
				passage = t.ETA
			}
		}
		h.windows[closingMembers(ids)] = lastClosing{w.Start, w.End, passage}
	}
	return h
}
