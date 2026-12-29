package native

import "math"

// Station-coded current-feed observations are not GPS or movement stamps.
// Retain the clocks of a confirmed forward station-code transition and the
// preceding observation, separately from the actual movement store.
type boardCoordinateTrack struct {
	Station, Direction           string
	Source, First, Before, Issue float64
}

func trackBoardCoordinate(t Train, source, issue float64, old boardCoordinateTrack) (boardCoordinateTrack, bool) {
	if t.CurrentStatus != "R" || trainKind(serviceCode(t.ID)) != "DART" || !validGateDirection(t.Direction) || source <= 0 || source > issue || issue-source > 90 {
		return boardCoordinateTrack{}, false
	}
	station := reportedStation(t)
	if station == "" {
		return boardCoordinateTrack{}, false
	}
	out := boardCoordinateTrack{Station: station, Direction: t.Direction, Source: source, Issue: issue}
	if old.Station == "" || old.Direction != t.Direction || issue <= old.Issue || issue-old.Issue > 120 || source < old.Source {
		return out, true
	}
	if station == old.Station {
		out.First, out.Before = old.First, old.Before
		return out, true
	}
	dir := 1.0
	if t.Direction == "N" {
		dir = -1
	}
	if source > old.Source && source-old.Source <= 120 && (ST[station]-ST[old.Station])*dir > 0 {
		out.First, out.Before = source, old.Source
	}
	return out, true
}

// Frozen development-only robust medians for the elapsed departure clock
// relative to the midpoint of two successive reported station-code clocks.
// Used only for northbound DARTs outside the existing near-exit policy.
var coordinateDepartureMidpointNorth = map[string]float64{
	"SMONT": 65, "GCDK": 76, "PERSE": 81, "BTSTN": 99.5, "BROCK": 93.5, "SHILL": 96.5, "SEAPT": 91.5, "TARA": 81,
}

func clockBucket(v float64, limits ...float64) int {
	for i, x := range limits {
		if v < x {
			return i
		}
	}
	return len(limits)
}

func (d *Day) coordinateDepartureTime(id string, k Key, issue, source, previousBoard float64, e boardEvidence, stock float64, seq []string, seen map[Key][]Stamp) (float64, bool) {
	direction := d.State.Meta[id].Direction
	if k.Event != "D" || trainKind(serviceCode(id)) != "DART" || direction != e.PositionDirection || !validGateDirection(direction) || source > issue || issue-source > 90 || previousBoard <= 0 || source <= previousBoard || source-previousBoard > 150 || e.PositionFirst <= 0 || e.PositionBefore <= 0 || e.PositionBefore >= e.PositionFirst || e.PositionFirst > issue || e.PositionFirst-e.PositionBefore > 120 {
		return stock, false
	}
	if _, near := nearExitCrossing(k.Code, direction); near {
		return stock, false
	}
	// The existing fallback is the fixed source clock minus 32s. Do not
	// overwrite any independently refined (near-platform) departure clock.
	if stock != source-32 {
		return stock, false
	}
	var correction float64
	if direction == "N" {
		elapsed, ok := coordinateDepartureMidpointNorth[k.Code]
		if !ok {
			return stock, false
		}
		target := (e.PositionFirst+e.PositionBefore)/2 + elapsed
		correction = .25 * math.Max(-40, math.Min(40, target-stock))
	} else {
		// Southbound: select the lag residual by length of position occupation
		// and interval between actual board source reports, on frozen dev days.
		if clockBucket(source-previousBoard, 35, 55, 80, 120) != 1 {
			return stock, false
		}
		var v float64
		switch clockBucket(source-e.PositionFirst, -30, 0, 30, 60, 90, 120, 180) {
		case 3:
			v = 11
		case 5:
			v = -2
		case 6:
			v = -6
		default:
			return stock, false
		}
		correction = .5 * math.Max(-20, math.Min(20, v))
	}
	candidate := math.Min(source, stock+math.RoundToEven(correction))
	if candidate == stock {
		return stock, false
	}
	// No adjusted inferred departure may contradict an earlier marker
	// already available at this issue. Later receipts do not choose it.
	pos := eventPosition(seq, k)
	if pos < 0 {
		return stock, false
	}
	for key, rs := range seen {
		p := eventPosition(seq, key)
		if p < 0 || p >= pos {
			continue
		}
		for _, s := range rs {
			if s.At <= issue && s.Time <= source && s.Time > candidate {
				return stock, false
			}
		}
	}
	return candidate, true
}

// An inferred correction may inform this train's own current anchor without
// pretending it was observed or feeding its synthetic clock to other trains'
// same-day historical analogs.
type coordinateAnchorKey struct {
	id      string
	marker  Key
	receipt float64
}
