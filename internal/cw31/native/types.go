// Package native implements the cw3.1 crossing forecast in Go.
package native

import (
	"maps"
	"slices"

	"crossingwatch/internal/corridor"
	"crossingwatch/internal/cw31/trajectory"
)

// Key and its timing types are shared with the trajectory and gate stages.
type Key = trajectory.Key
type Estimate = trajectory.Estimate
type Anchor = trajectory.Anchor
type Constraint = trajectory.Constraint
type Trip = trajectory.Trip
type Forecaster = trajectory.Forecaster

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

func orderedKeys[V any](m map[string]V) []string {
	return slices.Sorted(maps.Keys(m))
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
