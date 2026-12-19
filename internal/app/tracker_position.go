package app

import (
	"math"
	"sort"
	"strings"
)

// The public position feed is not guaranteed GPS. Only flag a large
// disagreement across a crossing; never use latitude as a passage timestamp.
func positionConflict(x *TrackedTrain, c Crossing, now int64) bool {
	if !x.PositionKnown || x.LastCurrent == 0 || now-x.LastCurrent > boardFresh || x.CurrentStatus != "R" || x.ReportedLat < 53.2 || x.ReportedLat > 53.5 || x.ReportedLon < -6.4 || x.ReportedLon > -6.0 {
		return false
	}
	return (x.Direction == "S" && x.Position > c.Km && x.ReportedLat > c.Lat+0.009) || (x.Direction == "N" && x.Position < c.Km && x.ReportedLat < c.Lat-0.009)
}

// LastLocation is a reported station name, not a timestamp or GPS fix.
// Require the fresh nonempty board reports to agree. Use it to reject a
// future passage contradicted by reported progress, never as a passage time.
func reportedBoardStation(x *TrackedTrain, now int64) (string, bool) {
	station := ""
	for k, b := range x.Board {
		if now-x.BoardSeen[k] > boardFresh {
			continue
		}
		code, recognized := boardReportedLocation(b.LastLocation)
		if !recognized {
			continue
		}
		if code == "" {
			return "", false
		}
		if station != "" && station != code {
			return "", false
		}
		station = code
	}
	return station, station != ""
}
func boardReportedLocation(location string) (string, bool) {
	aliases := map[string]string{"dublinconnolly": "CNLLY", "connolly": "CNLLY", "tarastreet": "TARA", "dublinpearse": "PERSE", "pearse": "PERSE", "grandcanaldock": "GCDK", "lansdowneroad": "LDWNE", "sandymount": "SMONT", "sydneyparade": "SIDNY", "booterstown": "BTSTN", "blackrock": "BROCK", "seapoint": "SEAPT", "salthillandmonkstown": "SHILL", "salthill": "SHILL", "dunlaoghaire": "DLERY", "dnlaoghaire": "DLERY"}
	loc := strings.ToLower(strings.TrimSpace(location))
	for _, prefix := range []string{"arrived ", "departed "} {
		if strings.HasPrefix(loc, prefix) {
			return aliases[norm(strings.TrimPrefix(loc, prefix))], true
		}
	}
	return "", false
}

// A past station board can keep returning an old LastLocation for the
// same service even when fetched now. Prefer a recent, corroborated source
// cohort, never the fetch timestamp. This can rule out a future passage but
// cannot supply an actual passage time or barrier state.
type boardProgress struct {
	station  string
	at       int64
	departed bool
}

func latestBoardProgress(x *TrackedTrain, now int64) boardProgress {
	type locationReport struct {
		at       int64
		loc      string
		departed bool
	}
	var reports []locationReport
	var newest int64
	for k, b := range x.Board {
		if now-x.BoardSeen[k] > boardFresh {
			continue
		}
		ts := boardSourceTime(b.ServerTime)
		if ts.IsZero() {
			continue
		}
		at := ts.Unix()
		if now-at > boardFresh || at > now+5 {
			continue
		}
		loc, recognized := boardReportedLocation(b.LastLocation)
		if !recognized {
			continue
		}
		reports = append(reports, locationReport{at, loc, strings.HasPrefix(strings.ToLower(strings.TrimSpace(b.LastLocation)), "departed ")})
		newest = max(newest, at)
	}
	station, matched, departed := "", 0, 0
	for _, r := range reports {
		if newest-r.at > 10 {
			continue
		}
		if r.loc == "" || (station != "" && station != r.loc) {
			return boardProgress{}
		}
		station = r.loc
		if r.at >= x.LastEvent {
			matched++
			if r.departed {
				departed++
			}
		}
	}
	if matched < 2 {
		return boardProgress{}
	}
	return boardProgress{station, newest, departed == matched}
}

func corroboratedBoardStation(x *TrackedTrain, now int64) (string, bool) {
	report := latestBoardProgress(x, now)
	return report.station, report.station != ""
}

func beyondCrossing(dir string, km float64, c Crossing) bool {
	return (dir == "S" && km > c.Km) || (dir == "N" && km < c.Km)
}

// Keep a provisional station-board estimate when movement is missing or
// conflicting. Require a fully downstream bracket when a stop is unresolved.
func boardOnlyCrossing(x *TrackedTrain, c Crossing, now int64, downstreamOfHold bool) (Train, bool) {
	var a, b Row
	var ka, kb float64
	for k, r := range x.Board {
		if now-x.BoardSeen[k] > boardFresh {
			continue
		}
		km := stations[k]
		before := (x.Direction == "S" && km < c.Km) || (x.Direction == "N" && km > c.Km)
		if before && (a.Station == "" || math.Abs(km-c.Km) < math.Abs(ka-c.Km)) {
			a = r
			a.Station = k
			ka = km
		}
		if !before && km != c.Km && (b.Station == "" || math.Abs(km-c.Km) < math.Abs(kb-c.Km)) {
			b = r
			b.Station = k
			kb = km
		}
	}
	if a.Station == "" || b.Station == "" || a.D <= 0 || b.A < a.D || b.A-a.D > 3600 {
		return Train{}, false
	}
	basis := "Conflicting movement records · provisional station estimate"
	if downstreamOfHold {
		upstreamIsAhead := (x.Direction == "S" && ka > x.Position) || (x.Direction == "N" && ka < x.Position)
		if !x.PositionKnown || !upstreamIsAhead || a.FallbackD || b.FallbackA || !plausibleRun(b.A-a.D, math.Abs(kb-ka)) {
			return Train{}, false
		}
		basis = "Departure unobserved · provisional estimate from downstream boards"
	}
	eta := a.D + int64(math.Round(float64(b.A-a.D)*(c.Km-ka)/(kb-ka)))
	if eta < now {
		return Train{}, false
	}
	kind := x.Kind
	if kind == "" {
		kind = "Train"
	}
	return Train{ID: x.ID, Code: x.Code, Direction: x.Direction, Kind: kind, ETA: eta, Uncertainty: 150, Basis: basis}, true
}

// A missing service is not proof of a clear crossing. Keep its uncertainty
// local to crossings on its last known route that it has not confirmed passed.
// Use cached stops/boards only to scope uncertainty, never to invent an ETA.
func staleAffects(x *TrackedTrain, c Crossing) bool {
	if x.Direction != "N" && x.Direction != "S" {
		return false
	}
	last, known := x.latest()
	if known && (last.Kind == "D" || last.Kind == "DESTINATION") {
		return false
	}
	if known && beyondCrossing(x.Direction, stations[last.Code], c) {
		return false
	}
	lo, hi := math.Inf(1), math.Inf(-1)
	add := func(k string) {
		if km, ok := stations[k]; ok {
			lo = math.Min(lo, km)
			hi = math.Max(hi, km)
		}
	}
	for k := range x.Board {
		add(k)
	}
	for k := range x.Stops {
		add(k)
	}
	if lo < c.Km && c.Km < hi {
		return true
	}
	// A through service with an incomplete cached route may still approach.
	if side(x.Origin) != "" && side(x.Destination) != "" && side(x.Origin) != side(x.Destination) {
		// Only infer relevance beyond a known upstream point; never use this
		// for a passage time. The stale record expires under existing retention.
		if x.Direction == "S" && lo < c.Km && side(x.Destination) == "S" {
			return true
		}
		if x.Direction == "N" && hi > c.Km && side(x.Destination) == "N" {
			return true
		}
	}
	return false
}

// learnedRun estimates typical movement in one direction between two observed
// stops. Sparse or inconsistent history is not evidence to replace a forecast.
func (s *sampleSet) learnedRun(km float64) int64 {
	if s == nil || len(s.Values) < 3 {
		return 0
	}
	v := append([]int64(nil), s.Values...)
	sort.Slice(v, func(i, j int) bool { return v[i] < v[j] })
	median := v[len(v)/2]
	lo, hi := v[len(v)/4], v[len(v)-1-len(v)/4]
	if !plausibleRun(median, km) || hi-lo > max(45, median/2) {
		return 0
	}
	return median
}

func plausibleRun(seconds int64, km float64) bool {
	return seconds >= 20 && seconds <= 900 && km > 0 && km*3600/float64(seconds) <= 180
}

func blockedSegment(plans []*Plan, p *Plan, a, b ForecastStop, arrival int64) bool {
	ka, kb := stations[a.Code], stations[b.Code]
	for _, lead := range plans {
		if lead == p || lead.X.Direction != p.X.Direction || !lead.OrderKnown {
			continue
		}
		x := lead.X
		if x.State != "at station" && x.State != "departure overdue" {
			continue
		}
		if (kb > ka && (x.Position <= ka || x.Position > kb)) ||
			(kb < ka && (x.Position >= ka || x.Position < kb)) {
			continue
		}
		if lead.Unresolved || x.State == "departure overdue" {
			return true
		}
		for _, stop := range lead.Stops {
			if stop.Code == x.LastLocation && !stop.ActualD && (stop.D <= x.LastEvent || stop.D >= arrival) {
				return true
			}
		}
	}
	return false
}
