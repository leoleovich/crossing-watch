package trajectory

import (
	"testing"
	"time"
)

func TestHistoricalDayTypeWeight(t *testing.T) {
	sat := float64(time.Date(2026, 12, 12, 8, 0, 0, 0, time.UTC).Unix())
	fri := sat - 86400
	sun := sat - 6*86400
	if historicalDayTypeWeight(sat, fri) != weekendWeekdayWeight {
		t.Fatal("weekday fallback weight on weekend")
	}
	if historicalDayTypeWeight(sat, sun) != 1 || historicalDayTypeWeight(sat, sat-7*86400) != 1 {
		t.Fatal("weekend history was downweighted")
	}
	if historicalDayTypeWeight(fri, fri-86400) != 1 || historicalDayTypeWeight(fri, sun) != 1 {
		t.Fatal("weekday prediction changed")
	}
}
