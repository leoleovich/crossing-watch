// Package corridor owns the shared geometry used by the app and forecast engine.
package corridor

import (
	"maps"
	"math"
	"slices"
)

type Crossing struct {
	ID   string  `json:"id"`
	Name string  `json:"name"`
	Km   float64 `json:"-"`
	Lat  float64 `json:"lat"`
	Lon  float64 `json:"lon"`
	Lead int64   `json:"-"`
}

// Distances along the mapped rail corridor from the Pearse GTFS reference.
// Crossing and stop points are projected onto the NTA DART track shape.
// These are map measurements, not surveyed positions or signalling distances.
var crossings = []Crossing{
	{"lansdowne", "Lansdowne Road", 1.647, 53.3340625, -6.2290937, 135},
	{"serpentine", "Serpentine Avenue", 2.141, 53.3305668, -6.2244976, 150},
	{"sandymount", "Sandymount Avenue", 2.535, 53.3277743, -6.2208420, 150},
	{"sydney", "Sydney Parade Avenue", 3.506, 53.3209402, -6.2117572, 150},
	{"merrion", "Merrion Gates", 4.183, 53.3163946, -6.2049591, 150},
}
var stations = map[string]float64{
	"CNLLY": -1.241, "TARA": -.633, "PERSE": 0, "GCDK": .820,
	"LDWNE": 1.663, "SMONT": 2.519, "SIDNY": 3.527, "BTSTN": 5.146,
	"BROCK": 6.502, "SEAPT": 7.495, "SHILL": 8.451, "DLERY": 9.684,
}

// Crossings returns the monitored crossings in north-to-south order.
func Crossings() []Crossing { return slices.Clone(crossings) }

// Stations returns a copy of the distances, in kilometres from the corridor reference point.
func Stations() map[string]float64 { return maps.Clone(stations) }

// Bracket finds the nearest available station on each side, returned in travel order.
func Bracket(direction string, km float64, codes []string) (string, string, bool) {
	lo, hi := "", ""
	var atLo, atHi float64
	for _, c := range codes {
		x, ok := stations[c]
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

var crossingDistances = func() map[string]float64 {
	m := make(map[string]float64, len(crossings))
	for _, c := range crossings {
		m[c.ID] = c.Km
	}
	return m
}()

// CrossingDistances returns crossing positions keyed by ID.
func CrossingDistances() map[string]float64 { return maps.Clone(crossingDistances) }

// TravelOrder returns monitored crossing IDs in the train's travel direction.
func TravelOrder(direction string) []string {
	if direction != "N" && direction != "S" {
		return nil
	}
	ids := make([]string, 0, len(crossings))
	for _, c := range crossings {
		ids = append(ids, c.ID)
	}
	if direction == "N" {
		slices.Reverse(ids)
	}
	return ids
}

// MinimumTravelSeconds is a modeling bound at a maximum speed of 25 m/s.
func MinimumTravelSeconds(a, b string) float64 {
	return math.Abs(crossingDistances[a]-crossingDistances[b]) * 1000 / 25.0
}
