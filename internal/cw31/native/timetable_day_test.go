package native

import (
	"crossingwatch/internal/cw31/history"
	"testing"
	"time"
)

func TestTimetableDayRank(t *testing.T) {
	sat := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	fri := sat.AddDate(0, 0, -1)
	sun := sat.AddDate(0, 0, -6)
	prevSat := sat.AddDate(0, 0, -7)
	if timetableDayRank(sat, prevSat) <= timetableDayRank(sat, sun) || timetableDayRank(sat, sun) <= timetableDayRank(sat, fri) {
		t.Fatal("incorrect weekend template order")
	}
	if timetableDayRank(fri, prevSat) != 0 || timetableDayRank(fri, fri.AddDate(0, 0, -1)) != 0 {
		t.Fatal("weekday fallback ranking changed")
	}
}
func TestWeekendTimetableCodeReuse(t *testing.T) {
	// Public embedded timetable fixture: service codes can have different origins.
	h, err := history.Load()
	if err != nil {
		t.Fatal(err)
	}
	sat, err := NewDay("2026-12-12", h)
	if err != nil {
		t.Fatal(err)
	}
	fri, err := NewDay("2026-12-11", h)
	if err != nil {
		t.Fatal(err)
	}
	if got := sat.Routes["E201"].Seq; len(got) == 0 || got[0] != "MHIDE" {
		t.Fatalf("Saturday route does not use matching published origin: %v", got)
	}
	if got := fri.Routes["E201"].Seq; len(got) == 0 || got[0] != "HOWTH" {
		t.Fatalf("weekday route changed: %v", got)
	}
	if len(sat.HistoryDates) < 10 {
		t.Fatal("weekend fallback reference days discarded")
	}
}
