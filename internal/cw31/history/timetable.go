package history

import "time"

// TimetableStop contains a published schedule offset only; no movement record
// or actual event from a later history day is consulted by this selector.
type TimetableStop struct {
	Code               string
	Arrival, Departure int32
}

func WeekdayTimetable(day time.Time) bool {
	return day.Weekday() != time.Saturday && day.Weekday() != time.Sunday
}

func TimetableDayRank(target, historical time.Time) int {
	if WeekdayTimetable(target) || WeekdayTimetable(historical) {
		return 0
	}
	if target.Weekday() == historical.Weekday() {
		return 2
	}
	return 1
}

// Timetable selects the most recent matching-day template for a service code.
// Do not look at the current civil day's completed history, even when the
// requested service date is tomorrow. Only the same bounded history cohort
// and ranking used by the normal timetable fallback is considered.
func (h *History) Timetable(code string, serviceDay, asOfDay time.Time) ([]TimetableStop, bool) {
	if h == nil {
		return nil, false
	}
	cutoff := serviceDay
	if asOfDay.Before(cutoff) {
		cutoff = asOfDay
	}
	limit := cutoff.Format(time.DateOnly)
	bestRank := -1
	var best *seedTemplate
	eligible := 0
	for i := len(h.Dates) - 1; i >= 0; i-- {
		date := h.Dates[i]
		if date >= limit {
			continue
		}
		when, err := time.Parse(time.DateOnly, date)
		if err != nil {
			continue
		}
		if WeekdayTimetable(serviceDay) && !WeekdayTimetable(when) {
			continue
		}
		eligible++
		if eligible > 26 {
			break
		}
		rank := TimetableDayRank(serviceDay, when)
		if rank <= bestRank {
			continue
		}
		rows := h.days[date]
		for j := len(rows) - 1; j >= 0; j-- {
			index := rows[j].template
			if index < 0 || index >= len(h.templates) {
				continue
			}
			t := &h.templates[index]
			if t.code != code {
				continue
			}
			best = t
			bestRank = rank
			break
		}
		if bestRank == TimetableDayRank(serviceDay, serviceDay) {
			break
		}
	}
	if best == nil {
		return nil, false
	}
	out := make([]TimetableStop, 0, len(best.stops))
	for _, s := range best.stops {
		out = append(out, TimetableStop{Code: s.code, Arrival: s.a, Departure: s.d})
	}
	return out, true
}
