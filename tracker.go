package main

import (
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
)

// All mutable tracker data belongs to the single polling goroutine. HTTP handlers
// read only an immutable forecast snapshot. Times are Unix seconds.
const (
	retention   = 600
	detailFresh = 240
	boardFresh  = 150
	maxTracked  = 256
	maxSamples  = 32
)

type Stop struct {
	Code                   string
	Order                  int
	Kind                   string
	Arrival, Departure     int64 // confirmed only
	ExpectedA, ExpectedD   int64
	ScheduledA, ScheduledD int64
	Updated                int64
}
type sampleSet struct{ Values []int64 }

func (s *sampleSet) add(n int64) {
	if n <= 0 || n > 1800 {
		return
	}
	if len(s.Values) == maxSamples {
		s.Values = append(s.Values[:0], s.Values[1:]...)
	}
	s.Values = append(s.Values, n)
}
func (s *sampleSet) median() int64 {
	if s == nil || len(s.Values) == 0 {
		return 0
	}
	v := append([]int64(nil), s.Values...)
	sort.Slice(v, func(i, j int) bool { return v[i] < v[j] })
	return v[len(v)/2]
}

type TrackedTrain struct {
	RouteSchedule                                             []Stop // current-day published route; never contains actual stamps
	ID, Code, Date, Direction, Kind, Origin, Destination      string
	LastSeen, LastBoard, LastDetail, LastAttempt, LastCurrent int64
	LastEvent                                                 int64
	LastLocation                                              string
	State                                                     string
	Delay                                                     int64
	ReportedLat, ReportedLon                                  float64
	PositionKnown                                             bool
	Position                                                  float64 // last confirmed station, not continuous GPS
	Ahead                                                     string
	Dwell                                                     int64
	Stops                                                     map[string]Stop // only configured corridor points
	Pending                                                   map[string][]PredictionSample
	Validated                                                 map[string]bool
	Learned                                                   map[string]bool
	Board                                                     map[string]Row
	BoardSeen                                                 map[string]int64
	CurrentStatus                                             string
	CurrentMessage                                            string
	DetailEmpty                                               bool
	DetailStatus                                              FeedStatus
}
type TrackerStats struct {
	CarriedProjections           int             `json:"carriedProjections,omitempty"`
	Tracked                      int             `json:"tracked"`
	Held                         int             `json:"held"`
	Stale                        int             `json:"stale"`
	MovementFresh                int             `json:"movementFresh"`
	MovementNeeded               int             `json:"movementNeeded"`
	MovementRequests             int             `json:"movementRequests"`
	CurrentFeed                  bool            `json:"currentFeed"`
	Validated                    int64           `json:"validatedPredictions"`
	MeanAbsError                 float64         `json:"meanAbsoluteErrorSeconds"`
	BaselineMAE                  float64         `json:"baselineMeanAbsoluteErrorSeconds"`
	LearnedSegments              int             `json:"learnedSegments"`
	CongestionAdjusted           int             `json:"congestionAdjusted"`
	FollowGraphLinked            int             `json:"followGraphLinked"`
	FollowCrossingAdjusted       int             `json:"followCrossingAdjusted"`
	ApproachCandidateAdjustments int             `json:"approachCandidateAdjustments"`
	ApproachCandidateValidation  []HorizonMetric `json:"approachCandidateValidation,omitempty"`
	Evicted                      int64           `json:"evicted"`
	HorizonErrors                []HorizonMetric `json:"horizonErrors,omitempty"`
	ValidationMethod             string          `json:"validationMethod"`
}
type Tracker struct {
	Trains                     map[string]*TrackedTrain
	LastPlans                  map[string][]ForecastStop
	CrossingConflicts          map[string][]string
	Runs                       map[string]*sampleSet
	Dwells                     map[string]*sampleSet
	HorizonTotals              map[int64]*horizonTotal
	FollowClearance            clearanceHistory
	CrossingOrder              map[string]crossingProgress
	Stats                      TrackerStats
	errorSum, baselineErrorSum int64
}

func NewTracker() *Tracker {
	return &Tracker{Trains: map[string]*TrackedTrain{}, Runs: map[string]*sampleSet{}, Dwells: map[string]*sampleSet{}, HorizonTotals: map[int64]*horizonTotal{}}
}
func canonicalDate(s string, now int64) string {
	s = strings.TrimSpace(s)
	for _, layout := range []string{"2 Jan 2006", "2006-01-02", "02/01/2006", "2/1/2006", time.RFC3339, "2006-01-02T15:04:05"} {
		if t, e := time.ParseInLocation(layout, s, dublin); e == nil {
			return t.Format("02 Jan 2006")
		}
	}
	if s == "" {
		return time.Unix(now, 0).In(dublin).Format("02 Jan 2006")
	}
	return s
}
func trainID(code, date string, now int64) string {
	return strings.ToUpper(strings.TrimSpace(code)) + "|" + canonicalDate(date, now)
}
func direction(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "n", "northbound":
		return "N"
	case "s", "southbound":
		return "S"
	}
	return ""
}
func (t *Tracker) get(code, date string, now int64) *TrackedTrain {
	id := trainID(code, date, now)
	if x := t.Trains[id]; x != nil {
		return x
	}
	if len(t.Trains) >= maxTracked {
		return nil
	}
	x := &TrackedTrain{ID: id, Code: strings.ToUpper(code), Date: canonicalDate(date, now), Stops: map[string]Stop{}, Pending: map[string][]PredictionSample{}, Validated: map[string]bool{}, Learned: map[string]bool{}, Board: map[string]Row{}, BoardSeen: map[string]int64{}}
	t.Trains[id] = x
	return x
}
func (t *Tracker) ingestBoards(rows []Row, now int64) {
	for _, r := range rows {
		if _, ok := stations[r.Station]; !ok || r.Code == "" {
			continue
		}
		if r.A > now+3600 && r.D > now+3600 {
			continue
		}
		x := t.get(r.Code, r.Date, now)
		if x == nil {
			continue
		}
		x.LastSeen = now
		x.LastBoard = now
		x.Board[r.Station] = r
		x.BoardSeen[r.Station] = now
		if d := direction(r.Direction); d != "" {
			x.Direction = d
		}
		if r.Kind != "" {
			x.Kind = r.Kind
		}
		x.Origin = r.Origin
		x.Destination = r.Destination
		if v, e := strconv.ParseInt(r.Late, 10, 64); e == nil {
			x.Delay = v * 60
		}
		if x.Direction == "" {
			x.Direction = side(r.Destination)
			if side(r.Origin) == x.Direction {
				x.Direction = ""
			}
		}
	}
}

// A successful board response is a new set, not an append-only log. Retain
// its old entries for route context but do not forecast from absent rows.
func (t *Tracker) reconcileBoards(rows []Row, successful []string, now int64) {
	ok := map[string]bool{}
	for _, k := range successful {
		ok[k] = true
	}
	present := map[string]map[string]bool{}
	for _, r := range rows {
		id := trainID(r.Code, r.Date, now)
		if present[id] == nil {
			present[id] = map[string]bool{}
		}
		present[id][r.Station] = true
	}
	for id, x := range t.Trains {
		for k := range x.Board {
			if ok[k] && !present[id][k] && now-x.BoardSeen[k] <= boardFresh {
				x.BoardSeen[k] = now - boardFresh - 1
			}
		}
	}
	t.ingestBoards(rows, now)
}

func (x *TrackedTrain) ordered() []Stop {
	out := make([]Stop, 0, len(x.Stops))
	for _, s := range x.Stops {
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Order != out[j].Order {
			return out[i].Order < out[j].Order
		}
		if x.Direction == "N" {
			return stations[out[i].Code] > stations[out[j].Code]
		}
		return stations[out[i].Code] < stations[out[j].Code]
	})
	return out
}
func (x *TrackedTrain) latest() (Stop, bool) {
	var last Stop
	var stamp int64
	for _, s := range x.ordered() {
		e := max(s.Arrival, s.Departure)
		if e > stamp || e != 0 && e == stamp && s.Order > last.Order {
			last = s
			stamp = e
		}
	}
	return last, stamp > 0
}
func (t *Tracker) ingestDetail(x *TrackedTrain, stops []Stop, now int64) {
	x.LastDetail = now
	x.DetailEmpty = len(stops) == 0
	if len(stops) == 0 {
		return
	}
	for _, s := range stops {
		old := x.Stops[s.Code]
		if s.Arrival == 0 {
			s.Arrival = old.Arrival
		}
		if s.Departure == 0 {
			s.Departure = old.Departure
		}
		// Missing expectations are not renewed by a successful fetch. Only
		// confirmed movement events persist across missing fields.
		s.Updated = now
		x.Stops[s.Code] = s
	}
	ss := x.ordered()
	if len(ss) > 1 {
		delta := stations[ss[len(ss)-1].Code] - stations[ss[0].Code]
		if delta > 0 {
			x.Direction = "S"
		} else if delta < 0 {
			x.Direction = "N"
		}
	}
	for i, s := range ss {
		for _, e := range []struct {
			k      string
			actual int64
		}{{s.Code + "/A", s.Arrival}, {s.Code + "/D", s.Departure}} {
			if e.actual == 0 || x.Validated[e.k] {
				continue
			}
			t.score(x.Pending[e.k], e.actual)
			x.Validated[e.k] = true
			delete(x.Pending, e.k)
		}
		if s.Arrival > 0 && s.Departure > s.Arrival && !x.Learned[s.Code+"/dwell"] {
			// Origin/destination layovers are not station dwells.
			if kind := strings.ToUpper(strings.TrimSpace(s.Kind)); kind != "O" && kind != "D" && kind != "DESTINATION" {
				addSample(t.Dwells, dwellKey(x.Direction, s.Code, kind), s.Departure-s.Arrival)
			}
			x.Learned[s.Code+"/dwell"] = true
		}
		if i > 0 {
			p := ss[i-1]
			k := p.Code + "/" + s.Code
			if p.Departure > 0 && s.Arrival > p.Departure && !x.Learned[k] {
				addSample(t.Runs, k, s.Arrival-p.Departure)
				x.Learned[k] = true
			}
		}
	}
}
func addSample(m map[string]*sampleSet, k string, v int64) {
	if m[k] == nil {
		m[k] = &sampleSet{}
	}
	m[k].add(v)
}
func abs64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

// Retain a service for as long as the feeds still report it. Old terminal or
// exit events may conflict with current boards; evicting on those events alone
// loses the evidence and causes rediscovery on every poll.
func (t *Tracker) evict(now int64) {
	for id, x := range t.Trains {
		if now-x.LastSeen > retention {
			delete(t.Trains, id)
			t.Stats.Evicted++
		}
	}
}
func (x *TrackedTrain) needsDetails(now int64) bool {
	if x.LastCurrent > 0 && now-x.LastCurrent <= boardFresh {
		return true
	}
	for k, r := range x.Board {
		if now-x.BoardSeen[k] <= boardFresh && min(r.A, r.D) <= now+1200 && max(r.A, r.D) >= now-600 {
			return true
		}
	}
	return x.LastDetail > 0 && now-x.LastSeen <= boardFresh
}
func (t *Tracker) candidates(now int64, budget int) []*TrackedTrain {
	out := []*TrackedTrain{}
	for _, x := range t.Trains {
		if x.needsDetails(now) {
			out = append(out, x)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].LastAttempt != out[j].LastAttempt {
			return out[i].LastAttempt < out[j].LastAttempt
		}
		return out[i].ID < out[j].ID
	})
	if len(out) > budget {
		out = out[:budget]
	}
	return out
}
func (x *TrackedTrain) updateState(now int64) {
	x.State = "scheduled"
	x.PositionKnown = false
	x.Ahead = ""
	x.Dwell = 0
	last, ok := x.latest()
	if ok {
		x.LastEvent = max(last.Arrival, last.Departure)
		x.Position = stations[last.Code]
		x.PositionKnown = true
		x.LastLocation = last.Code
		if last.Departure > 0 {
			x.State = "departed"
		} else if last.Arrival > 0 {
			x.State = "at station"
			x.Dwell = max(0, now-last.Arrival)
			expected := last.ExpectedD
			if b, yes := x.Board[last.Code]; yes && x.BoardSeen[last.Code] >= last.Updated {
				expected = max(expected, b.D)
			}
			if last.Kind == "D" || last.Kind == "DESTINATION" {
				x.State = "completed"
			} else if expected > 0 && now > expected {
				x.State = "departure overdue"
			}
		}
	}
	if x.LastDetail == 0 || now-x.LastDetail > detailFresh || x.DetailEmpty {
		if x.needsDetails(now) {
			x.State = "unconfirmed"
		}
	}
	if now-x.LastSeen > boardFresh {
		x.State = "stale"
	}
}

// A stop timeline merges public expectations with confirmed events. It does not
// extrapolate a train beyond an overdue departure or invent a running speed.
type ForecastStop struct {
	Code                   string
	A, D                   int64
	ActualA, ActualD       bool
	BaseA, BaseD           int64
	PublishedA, PublishedD bool // live expectation, not scheduled or copied fallback
}
type Plan struct {
	X                 *TrackedTrain
	Stops             []ForecastStop
	Adjusted          bool
	Unresolved        bool
	InferredDeparture bool
	ReportedDeparture string
	QueuedOnPath      bool
	QueueBlockedAt    string
	Uncertainty       int64
	OrderKnown        bool
	Chained           bool // stops re-anchored on learned recorded run/dwell (chain.go)
	anchor            int  // index of the latest confirmed stop, -1 if none
}

func (t *Tracker) plan(x *TrackedTrain, now int64) *Plan {
	p := &Plan{X: x, Uncertainty: 60, OrderKnown: x.PositionKnown && now-x.LastEvent <= retention, anchor: -1}
	if reported, ok := reportedBoardStation(x, now); ok && x.PositionKnown && stations[reported] != x.Position {
		p.OrderKnown = false
	}
	if x.Direction == "" {
		return p
	}
	all := map[string]ForecastStop{}
	for k, r := range x.Board {
		if now-x.BoardSeen[k] > boardFresh {
			continue
		}
		all[k] = ForecastStop{Code: k, A: r.A, D: r.D, BaseA: r.A, BaseD: r.D, PublishedA: !r.FallbackA, PublishedD: !r.FallbackD}
	}
	for k, s := range x.Stops {
		f := all[k]
		f.Code = k
		if s.ExpectedA > 0 && now-s.Updated <= detailFresh && f.A == 0 {
			f.A = s.ExpectedA
			f.PublishedA = true
		}
		if s.ExpectedD > 0 && now-s.Updated <= detailFresh && f.D == 0 {
			f.D = s.ExpectedD
			f.PublishedD = true
		}
		if f.A == 0 {
			f.A = s.ScheduledA
		}
		if f.D == 0 {
			f.D = s.ScheduledD
		}
		f.BaseA = f.A
		f.BaseD = f.D
		if s.Arrival > 0 {
			f.A = s.Arrival
			f.ActualA = true
		}
		if s.Departure > 0 {
			f.D = s.Departure
			f.ActualD = true
		}
		all[k] = f
	}
	for _, f := range all {
		if f.A == 0 {
			f.A = f.D
		}
		if f.D == 0 {
			f.D = f.A
		}
		if f.A > 0 && f.D > 0 {
			p.Stops = append(p.Stops, f)
		}
	}
	sort.Slice(p.Stops, func(i, j int) bool {
		if x.Direction == "N" {
			return stations[p.Stops[i].Code] > stations[p.Stops[j].Code]
		}
		return stations[p.Stops[i].Code] < stations[p.Stops[j].Code]
	})
	last, known := x.latest()
	lastIndex := -1
	for i, s := range p.Stops {
		if known && s.Code == last.Code {
			lastIndex = i
		}
	}
	p.anchor = lastIndex
	// An observed arrival without a departure establishes that a train may
	// still be held, not when it will leave. Do not shift its ETA forward with
	// the poll clock. Only a fresh future departure or a coherent next-stop
	// arrival plus independent runtime evidence can support a new estimate.
	if lastIndex >= 0 && last.Arrival > 0 && last.Departure == 0 &&
		last.Kind != "D" && last.Kind != "DESTINATION" {
		f := &p.Stops[lastIndex]
		// A published departure in the past is not evidence of a hold: the
		// published dwell is often 0 s and departures appear ~65 s late. Only
		// a dwell beyond the learned p90 plus reporting lag is treated as held.
		if !(f.PublishedD && f.BaseD >= f.A && f.BaseD >= now) && !t.normalDwellInProgress(x, f.Code, last.Arrival, now) {
			p.Uncertainty = 150
			p.Unresolved = true
			if lastIndex+1 < len(p.Stops) {
				next := p.Stops[lastIndex+1]
				km := math.Abs(stations[next.Code] - stations[f.Code])
				run := t.Runs[f.Code+"/"+next.Code].learnedRun(km)
				if run == 0 {
					depart, arrive := last.ScheduledD, x.Stops[next.Code].ScheduledA
					d := arrive - depart
					if depart > 0 && plausibleRun(d, km) {
						run = d
					}
				}
				if !next.ActualA && next.PublishedA && run > 0 {
					depart := next.BaseA - run
					report := latestBoardProgress(x, now)
					// Matching station boards can say the train left before
					// movement detail reflects it. Anchor to the published
					// next stop and a plausible run, never to the poll clock.
					reported := report.station == f.Code && report.departed && now-report.at <= 90 &&
						depart <= report.at && next.BaseA > now
					if depart >= f.A && ((depart >= now && depart >= f.D) || reported) {
						f.D = depart
						p.InferredDeparture = true
						if reported && depart < now {
							p.ReportedDeparture = f.Code
						}
						p.Adjusted = true
						p.Unresolved = false
					}
				}
			}
			if p.Unresolved {
				return p
			}
		}
	}
	// Preserve published expectations unless a confirmed movement or overdue
	// departure contradicts them. Learned medians are fallback values, not floors.
	// A confirmed current-stop arrival with missing dwell may be repaired separately.
	for i := range p.Stops {
		f := &p.Stops[i]
		if i < lastIndex {
			continue
		}
		a, d := f.A, f.D
		dwell := int64(0)
		if f.BaseA > 0 && f.BaseD >= f.BaseA {
			dwell = f.BaseD - f.BaseA
		}
		if i > 0 && i > lastIndex {
			prev := p.Stops[i-1]
			if !f.ActualA && f.A <= prev.D && (prev.ActualD || (prev.BaseD > 0 && prev.D > prev.BaseD)) {
				run := int64(0)
				if prev.BaseD > 0 && f.BaseA >= prev.BaseD {
					run = f.BaseA - prev.BaseD
				}
				if run == 0 {
					run = t.Runs[prev.Code+"/"+f.Code].median()
				}
				f.A = max(f.A, prev.D+run)
			}
		}
		if !f.ActualD {
			if (f.ActualA && i != lastIndex) || f.A > a {
				f.D = max(f.D, f.A+dwell)
			}
		}
		if f.A != a || f.D != d {
			p.Adjusted = true
		}
	}
	if x.State == "departure overdue" || x.State == "unconfirmed" || x.State == "stale" {
		p.Uncertainty = 150
	}
	return p
}

// Queue constraints apply only to same-direction services with confirmed order
// on a shared portion of the passenger corridor. No inferred signal aspects.
func (t *Tracker) constrain(plans []*Plan) {
	for _, dir := range []string{"N", "S"} {
		q := []*Plan{}
		for _, p := range plans {
			if p.X.Direction == dir && p.OrderKnown && p.X.State != "stale" && p.X.State != "unconfirmed" && p.X.State != "completed" && !p.Unresolved {
				q = append(q, p)
			}
		}
		sort.Slice(q, func(i, j int) bool {
			a, b := q[i].X, q[j].X
			if a.Position == b.Position {
				if a.LastEvent == b.LastEvent {
					return a.ID < b.ID
				}
				return a.LastEvent < b.LastEvent
			}
			if dir == "S" {
				return a.Position > b.Position
			}
			return a.Position < b.Position
		})
		for i := 1; i < len(q); i++ {
			f := q[i]
			for j := i - 1; j >= 0; j-- {
				lead := q[j]
				if lead.X.Position == f.X.Position || (lead.X.State != "at station" && lead.X.State != "departure overdue" && !lead.Adjusted) {
					continue
				}
				delta := int64(0)
				shared := false
				for k := range f.Stops {
					s := &f.Stops[k]
					if s.ActualA || s.ActualD || (dir == "S" && stations[s.Code] < lead.X.Position) || (dir == "N" && stations[s.Code] > lead.X.Position) {
						continue
					}
					if delta > 0 {
						s.A += delta
						s.D += delta
					}
					for _, l := range lead.Stops {
						if l.Code != s.Code {
							continue
						} // only future shared stops, no assumed junction priority
						if !l.ActualD && s.A < l.D {
							shift := l.D - s.A
							s.A += shift
							s.D += shift
							delta += shift
							shared = true
						}
						break
					}
				}
				if shared {
					f.Adjusted = true
					f.X.Ahead = lead.X.ID
					f.Uncertainty = max(f.Uncertainty, 90)
					break
				}
			}
		}
	}
}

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

func (t *Tracker) predictions(now int64) (map[string][]Train, TrackerStats) {
	ps := []*Plan{}
	st := t.Stats
	st.Tracked = len(t.Trains)
	st.Held = 0
	st.Stale = 0
	st.MovementFresh = 0
	st.MovementNeeded = 0
	st.CongestionAdjusted = 0
	st.LearnedSegments = len(t.Runs)
	for _, x := range t.Trains {
		x.updateState(now)
		if x.State == "departure overdue" {
			// Overdue against a ~0 s published dwell is normal; only a dwell
			// beyond the learned p90 plus reporting lag is a hold.
			if last, ok := x.latest(); ok && last.Departure == 0 && t.normalDwellInProgress(x, last.Code, last.Arrival, now) {
				x.State = "at station"
			}
		}
		if x.State == "departure overdue" {
			st.Held++
		}
		if x.State == "stale" {
			st.Stale++
		}
		if x.needsDetails(now) {
			st.MovementNeeded++
			if x.LastDetail > 0 && now-x.LastDetail <= detailFresh && !x.DetailEmpty {
				st.MovementFresh++
			}
		}
		if x.State == "stale" {
			continue
		}
		ps = append(ps, t.plan(x, now))
	}
	// Repair confirmed anchors before checking dependent legs against leaders.
	for _, p := range ps {
		t.chainAnchor(p, now)
	}
	for _, p := range ps {
		t.chainForward(p, ps, now)
	}
	t.constrain(ps)
	st.FollowGraphLinked = t.followGraph(ps, now)
	t.projectOrder(ps, now)
	t.LastPlans = make(map[string][]ForecastStop, len(ps))
	for _, p := range ps {
		t.LastPlans[p.X.ID] = append([]ForecastStop(nil), p.Stops...)
	}
	out := map[string][]Train{}
	t.CrossingConflicts = map[string][]string{}
	staleConflict := map[string]bool{}
	for _, c := range crossings {
		out[c.ID] = []Train{}
	}
	for _, x := range t.Trains {
		if x.State != "stale" {
			continue
		}
		reported, ok := corroboratedBoardStation(x, now)
		for _, c := range crossings {
			if staleAffects(x, c) && !(ok && beyondCrossing(x.Direction, stations[reported], c)) {
				staleConflict[c.ID] = true
				t.CrossingConflicts[c.ID] = append(t.CrossingConflicts[c.ID], x.ID)
			}
		}
	}
	for _, p := range ps {
		x := p.X
		if p.Adjusted {
			st.CongestionAdjusted++
		}
		for _, s := range p.Stops {
			for _, e := range []struct {
				k                 string
				a, b              int64
				actual, published bool
			}{{s.Code + "/A", s.A, s.BaseA, s.ActualA, s.PublishedA}, {s.Code + "/D", s.D, s.BaseD, s.ActualD, s.PublishedD}} {
				if !p.Unresolved && !e.actual && e.published && !x.Validated[e.k] && e.a > 0 && e.b > 0 && max(e.a, e.b) >= now-600 && min(e.a, e.b) <= now+1800 {
					x.Pending[e.k] = recordPrediction(x.Pending[e.k], PredictionSample{now, e.a, e.b})
				}
			}
		}
		reported, reportedOK := reportedBoardStation(x, now)
		recentStation, recentOK := corroboratedBoardStation(x, now)
		for _, c := range crossings {
			downstream := recentOK && beyondCrossing(x.Direction, stations[recentStation], c)
			bracket := false
			for i := 1; i < len(p.Stops); i++ {
				ka, kb := stations[p.Stops[i-1].Code], stations[p.Stops[i].Code]
				if math.Min(ka, kb) < c.Km && c.Km < math.Max(ka, kb) {
					bracket = true
					break
				}
			}
			if !bracket && x.needsDetails(now) && staleAffects(x, c) && !downstream && !(reportedOK && beyondCrossing(x.Direction, stations[reported], c)) {
				t.CrossingConflicts[c.ID] = append(t.CrossingConflicts[c.ID], x.ID)
				continue
			}
			passed := x.PositionKnown && ((x.Direction == "S" && x.Position > c.Km) || (x.Direction == "N" && x.Position < c.Km))
			if !downstream && positionConflict(x, c, now) {
				relevant := false
				for i := 1; i < len(p.Stops); i++ {
					ka, kb := stations[p.Stops[i-1].Code], stations[p.Stops[i].Code]
					if math.Min(ka, kb) < c.Km && c.Km < math.Max(ka, kb) {
						relevant = true
						break
					}
				}
				if relevant {
					t.CrossingConflicts[c.ID] = append(t.CrossingConflicts[c.ID], x.ID)
					if tr, ok := boardOnlyCrossing(x, c, now, false); ok {
						out[c.ID] = append(out[c.ID], tr)
					}
				}
				continue
			}
			for i := 1; i < len(p.Stops); i++ {
				a, b := p.Stops[i-1], p.Stops[i]
				ka, kb := stations[a.Code], stations[b.Code]
				if !(math.Min(ka, kb) < c.Km && c.Km < math.Max(ka, kb)) {
					continue
				}
				// A stale predicted passage is not a confirmed event. Keep a
				// completed recent passage from actual movements, if available.
				if !(a.ActualD && b.ActualA) {
					if downstream {
						break
					}
					if reportedOK && beyondCrossing(x.Direction, stations[reported], c) {
						if x.PositionKnown && !passed {
							t.CrossingConflicts[c.ID] = append(t.CrossingConflicts[c.ID], x.ID)
						}
						break
					}
					// The board-anchored estimate applies to the immediate leg
					// only; later departures still need their own evidence.
					unresolved := p.Unresolved || p.ReportedDeparture != "" && a.Code != p.ReportedDeparture
					if unresolved && !passed {
						t.CrossingConflicts[c.ID] = append(t.CrossingConflicts[c.ID], x.ID)
						if tr, ok := boardOnlyCrossing(x, c, now, true); ok {
							out[c.ID] = append(out[c.ID], tr)
						}
						break
					}
				}
				if (passed && !(a.ActualD && b.ActualA)) || b.ActualA && !a.ActualD {
					break
				}
				if b.ActualA && b.A < now-240 {
					break
				}
				arrival := b.A
				movingEstimate := false
				if a.ActualD && !b.ActualA && !b.ActualD && x.State == "departed" &&
					x.LastLocation == a.Code && now >= a.D && now-a.D <= retention &&
					p.OrderKnown && x.Ahead == "" && !p.Unresolved && !staleConflict[c.ID] {
					run := t.Runs[a.Code+"/"+b.Code].learnedRun(math.Abs(kb - ka))
					// "<=": chainForward may already have placed the arrival here.
					if run > 0 && a.D+run <= arrival && !blockedSegment(ps, p, a, b, a.D+run) {
						arrival = a.D + run
						movingEstimate = true
					}
				}
				if arrival < a.D || arrival-a.D > 3600 {
					break
				}
				eta := a.D + int64(math.Round(float64(arrival-a.D)*(c.Km-ka)/(kb-ka)))
				if !b.ActualA && eta < now {
					// An expired ETA without a downstream confirmation is unresolved,
					// not a new passage occurring on every poll.
					if (x.PositionKnown && !passed && x.State != "completed") ||
						(x.LastCurrent > 0 && now-x.LastCurrent <= boardFresh && x.CurrentStatus == "R") {
						t.CrossingConflicts[c.ID] = append(t.CrossingConflicts[c.ID], x.ID)
					}
					break
				}
				unc := p.Uncertainty
				if math.Abs(kb-ka) >= 2 {
					unc = max(unc, 150)
				}
				basis := "Station forecast"
				if x.LastDetail > 0 && now-x.LastDetail <= detailFresh && !x.DetailEmpty {
					basis = "Movement-informed forecast"
				}
				if p.Chained {
					basis = "Learned run/dwell from last movement"
				}
				if p.Adjusted {
					basis = "Congestion-adjusted forecast"
				}
				if x.State == "departure overdue" {
					basis = "Departure overdue · uncertain"
				}
				if p.InferredDeparture {
					basis = "Departure unobserved · next-station forecast"
				}
				if p.ReportedDeparture != "" {
					basis = "Departure reported by station boards · estimated passage"
					// Keep the chart marker provisional until movement data
					// supplies the actual departure; this is still a projection.
					t.CrossingConflicts[c.ID] = append(t.CrossingConflicts[c.ID], x.ID)
				}
				if p.QueuedOnPath {
					basis = "Adjusted for train ahead on shared route"
				}
				if movingEstimate {
					basis = "Learned run after observed departure"
				}
				if a.ActualD && b.ActualA {
					basis = observedPassageBasis
				}
				kind := x.Kind
				if kind == "" {
					kind = "Train"
				}
				out[c.ID] = append(out[c.ID], Train{ID: x.ID, Code: x.Code, Direction: x.Direction, Kind: kind, ETA: eta,
					Uncertainty: unc, Basis: basis,
					PassThrough: !p.Unresolved && !p.InferredDeparture && passThroughAtCrossing(x, c, now)})
				break
			}
		}
	}
	for k, trains := range out {
		// The public feed can give two different services the same minute.
		// Never invent a headway or merge them into one closure; widen the
		// individual estimates and identify the ambiguity in their basis.
		for i := 0; i < len(trains); i++ {
			for j := i + 1; j < len(trains); j++ {
				if trains[i].Direction == trains[j].Direction && trains[i].ID != trains[j].ID && trains[i].ETA == trains[j].ETA {
					for _, ix := range []int{i, j} {
						trains[ix].Uncertainty = max(trains[ix].Uncertainty, 150)
						if !strings.Contains(trains[ix].Basis, "equal ETAs") {
							trains[ix].Basis += " · equal ETAs, ordering unknown"
						}
					}
				}
			}
		}
		out[k] = trains
	}
	for k := range t.CrossingConflicts {
		sort.Strings(t.CrossingConflicts[k])
		ids := t.CrossingConflicts[k]
		unique := ids[:0]
		for _, id := range ids {
			if len(unique) == 0 || unique[len(unique)-1] != id {
				unique = append(unique, id)
			}
		}
		t.CrossingConflicts[k] = unique
	}
	st.ValidationMethod = "latest paired published forecast issued before actual event; horizons use actual event minus lead time"
	st.HorizonErrors = t.horizonMetrics()
	if st.Validated > 0 {
		st.MeanAbsError = float64(t.errorSum) / float64(st.Validated)
		st.BaselineMAE = float64(t.baselineErrorSum) / float64(st.Validated)
	}
	return out, st
}
