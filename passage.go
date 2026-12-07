package main

import "strings"

// Classify local non-stop running from explicit fresh Irish Rail timing points,
// not a train's branding or a missing stop. A fresh station board or timetabled
// dwell can contradict an otherwise non-stopping movement row.
func passThroughAtCrossing(x *TrackedTrain, c Crossing, now int64) bool {
	if x.LastDetail <= 0 || x.LastDetail > now || now-x.LastDetail > detailFresh || x.DetailEmpty || x.State == "departure overdue" {
		return false
	}
	var points []string
	switch c.ID {
	case "lansdowne":
		points = []string{"LDWNE"}
	case "serpentine":
		points = []string{"LDWNE", "SMONT"}
	case "sandymount":
		points = []string{"SMONT"}
	case "sydney":
		points = []string{"SIDNY"}
	case "merrion":
		points = []string{"SIDNY", "BTSTN"}
	default:
		return false
	}
	for _, code := range points {
		s, ok := x.Stops[code]
		if !ok || s.Updated != x.LastDetail || strings.ToUpper(strings.TrimSpace(s.Kind)) != "T" {
			return false
		}
		if s.ScheduledA > 0 && s.ScheduledD > s.ScheduledA {
			return false
		}
		if b, has := x.Board[code]; has && x.BoardSeen[code] > 0 && x.BoardSeen[code] <= now && now-x.BoardSeen[code] <= boardFresh {
			loc := strings.ToUpper(strings.TrimSpace(b.Location))
			if loc == "S" || loc == "O" || loc == "D" || (loc != "T" && (b.A > 0 || b.D > 0)) {
				return false
			}
		}
	}
	return true
}
