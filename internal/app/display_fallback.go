package app

import (
	"time"
)

const forecastFallbackMaxAge = 5 * 60 // seconds from the original healthy forecast

// A mostly missing primary feed should not displace a useful forecast
// from the preceding poll. Late movement details alone are not this outage.
func primaryFeedInterrupted(snapshot Snapshot) bool {
	return snapshot.Mode == "unavailable" ||
		snapshot.Mode == "partial" && !snapshot.Stats.CurrentFeed && len(snapshot.Boards) < len(stations)/2
}

// Never change the forecast's issue time or extrapolate a new closure just
// because upstream fails. Keep failed polls independently visible in diagnostics.
func forecastForDisplay(current, last Snapshot, now int64) Snapshot {
	if current.ForecastModel == "cw3.1" && (current.Mode == "unavailable" || current.Fetched > 0 && now-current.Fetched >= snapshotFresh) {
		current.Mode = "unavailable"
		current.Windows = nil
		return current
	}
	stale := current.Fetched > 0 && now-current.Fetched >= snapshotFresh
	if !primaryFeedInterrupted(current) && !stale {
		return current
	}
	if last.Fetched > 0 && now >= last.Fetched && now-last.Fetched < forecastFallbackMaxAge {
		last.Mode = "cached"
		last.Reasons = append(append([]Reason(nil), last.Reasons...),
			Reason{"feed_unavailable_cached", "Showing the last forecast while the live feed is unavailable", 0})
		return last
	}
	if stale && current.Mode != "unavailable" {
		return Snapshot{Fetched: current.Fetched, Mode: "unavailable", Version: current.Version, Crossings: current.Crossings,
			Reasons: []Reason{{"snapshot_stale", "Last completed poll is too old", 0}}}
	}
	return current
}

func retryPollDelay(base time.Duration, failures int) time.Duration {
	switch failures {
	case 1:
		return min(base, 8*time.Second)
	case 2:
		return min(base, 15*time.Second)
	case 3:
		return min(base, 30*time.Second)
	default:
		return base
	}
}
