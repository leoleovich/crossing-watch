// Package native implements the cw3.1 crossing forecast in Go.
package native

import (
	"sort"

	"crossingwatch/internal/corridor"
)

type Key struct{ Code, Event string }
type Estimate [4]float64 // median, p10, p90, sample count
type Anchor struct {
	Code, Event string
	Time        float64
}
type Constraint struct {
	Key    Key
	Lo, Hi *float64
}

var ST = corridor.Stations()
var CX, CrossingOrder = crossingGeometry()

func crossingGeometry() (map[string]float64, []string) {
	crossings := corridor.Crossings()
	distances := make(map[string]float64, len(crossings))
	order := make([]string, 0, len(crossings))
	for _, c := range crossings {
		distances[c.ID] = c.Km
		order = append(order, c.ID)
	}
	return distances, order
}

// bracket finds the nearest available station on each side, returned in travel order.
func bracket(direction string, km float64, codes []string) (string, string, bool) {
	lo, hi := "", ""
	var atLo, atHi float64
	for _, c := range codes {
		x, ok := ST[c]
		if !ok {
			continue
		}
		if x == km {
			return "", "", false // the interpolation requires strictly bracketing the crossing
		}
		if x < km && (lo == "" || x > atLo) {
			lo, atLo = c, x
		} else if x > km && (hi == "" || x < atHi) {
			hi, atHi = c, x
		}
	}
	if direction == "N" {
		lo, hi = hi, lo
	}
	return lo, hi, lo != "" && hi != ""
}

func orderedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

type Request struct {
	Epoch        int64
	UTCOffset    int
	Available    bool
	Trains       []Train
	Routes       map[string][]Stop
	Cancelled    []string // explicit cancellation notices, keyed by service ID
	ExcludeCarry []string // input deliberately filtered by the caller
}

type Train struct {
	ID, Code, Direction, Kind, Origin, Destination string
	State, LastLocation, CurrentStatus             string
	LastDetail, LastCurrent, LastEvent, LastBoard  int64
	DelaySeconds, DwellSeconds                     int64
	ReportedLat, ReportedLon                       float64
	MovementEmpty                                  bool
	Boards                                         []Board
	Stops                                          []Stop
}

type Board struct {
	Station, SourceTime, LastLocation        string
	Seen, ExpectedArrival, ExpectedDeparture int64
}

type Stop struct {
	Code, Kind                                 string
	Order                                      int
	Arrival, Departure, ScheduledA, ScheduledD int64
}
