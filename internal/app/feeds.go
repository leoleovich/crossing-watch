package app

import (
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
)

const apiRoot = "https://api.irishrail.ie/realtime/realtime.asmx/"

func pollInterval() time.Duration {
	if n, e := strconv.Atoi(os.Getenv("POLL_SECONDS")); e == nil && n >= 30 && n <= 120 {
		return time.Duration(n) * time.Second
	}
	return 45 * time.Second
}
func detailBudget() int {
	if n, e := strconv.Atoi(os.Getenv("MOVEMENT_BUDGET")); e == nil && n >= 1 && n <= 24 {
		return n
	}
	return 12
}
func xmlFetch(ctx context.Context, endpoint string, params url.Values) ([]byte, error) {
	req, e := http.NewRequestWithContext(ctx, "GET", apiRoot+endpoint+"?"+params.Encode(), nil)
	if e != nil {
		return nil, e
	}
	req.Header.Set("User-Agent", "CrossingWatch/0.5 personal journey planner")
	r, e := client.Do(req)
	if e != nil {
		return nil, e
	}
	defer r.Body.Close()
	if r.StatusCode != 200 {
		return nil, fmt.Errorf("HTTP %d", r.StatusCode)
	}
	data, e := io.ReadAll(io.LimitReader(r.Body, (2<<20)+1))
	if len(data) > 2<<20 {
		return nil, fmt.Errorf("response too large")
	}
	return data, e
}

type Current struct {
	Code      string `xml:"TrainCode"`
	Date      string `xml:"TrainDate"`
	Status    string `xml:"TrainStatus"`
	Latitude  string `xml:"TrainLatitude"`
	Longitude string `xml:"TrainLongitude"`
	Message   string `xml:"PublicMessage"`
	Direction string `xml:"Direction"`
}
type currentXML struct {
	XMLName xml.Name  `xml:"ArrayOfObjTrainPositions"`
	Rows    []Current `xml:"objTrainPositions"`
}

func fetchCurrent(ctx context.Context) ([]Current, error) {
	data, e := xmlFetch(ctx, "getCurrentTrainsXML", nil)
	if e != nil {
		return nil, e
	}
	var x currentXML
	e = xml.Unmarshal(data, &x)
	return x.Rows, e
}
func (t *Tracker) ingestCurrent(rows []Current, now int64) {
	for _, r := range rows {
		if r.Code == "" {
			continue
		}
		id := trainID(r.Code, r.Date, now)
		x := t.Trains[id]
		lat, e1 := strconv.ParseFloat(r.Latitude, 64)
		lon, e2 := strconv.ParseFloat(r.Longitude, 64)
		near := e1 == nil && e2 == nil && lat >= 53.28 && lat <= 53.39 && lon >= -6.31 && lon <= -6.10
		if x == nil {
			if !near || direction(r.Direction) == "" {
				continue
			}
			x = t.get(r.Code, r.Date, now)
			if x == nil {
				continue
			}
		}
		if !near && (x.LastBoard == 0 || now-x.LastBoard > boardFresh) {
			continue
		}
		x.LastCurrent = now
		x.LastSeen = now
		x.CurrentStatus = r.Status
		x.CurrentMessage = r.Message
		if d := direction(r.Direction); d != "" && x.Direction == "" {
			x.Direction = d
		}
		if e1 == nil && e2 == nil {
			x.ReportedLat = lat
			x.ReportedLon = lon
		}
	}
}

type movementXML struct {
	XMLName xml.Name      `xml:"ArrayOfObjTrainMovements"`
	Rows    []movementRow `xml:"objTrainMovements"`
}
type movementRow struct {
	Code     string `xml:"TrainCode"`
	Date     string `xml:"TrainDate"`
	Location string `xml:"LocationCode"`
	Order    string `xml:"LocationOrder"`
	Kind     string `xml:"LocationType"`
	EA       string `xml:"ExpectedArrival"`
	ED       string `xml:"ExpectedDeparture"`
	SA       string `xml:"ScheduledArrival"`
	SD       string `xml:"ScheduledDeparture"`
	A        string `xml:"Arrival"`
	D        string `xml:"Departure"`
}

func parseMovements(data []byte, x *TrackedTrain, now int64) ([]Stop, error) {
	return parseMovementRoute(data, x, now, false)
}

func parseMovementRoute(data []byte, x *TrackedTrain, now int64, full bool) ([]Stop, error) {
	var m movementXML
	if e := xml.Unmarshal(data, &m); e != nil {
		return nil, e
	}
	out := []Stop{}
	for _, r := range m.Rows {
		if r.Code != "" && trainID(r.Code, r.Date, now) != x.ID {
			return nil, fmt.Errorf("movement service mismatch")
		}
		k := strings.ToUpper(strings.TrimSpace(r.Location))
		if _, ok := stations[k]; k == "" || !ok && !full {
			continue
		}
		order, e := strconv.Atoi(r.Order)
		if e != nil {
			continue
		}
		ref := time.Unix(now, 0)
		if b, ok := x.Board[k]; ok && b.A > 0 {
			ref = time.Unix(b.A, 0)
		}
		s := Stop{Code: k, Order: order, Kind: strings.ToUpper(r.Kind), ExpectedA: clock(r.EA, ref), ExpectedD: clock(r.ED, ref), ScheduledA: clock(r.SA, ref), ScheduledD: clock(r.SD, ref), Arrival: clock(r.A, ref), Departure: clock(r.D, ref)}
		if s.Arrival > now+5 {
			s.Arrival = 0
		}
		if s.Departure > now+5 {
			s.Departure = 0
		}
		out = append(out, s)
	}
	return out, nil
}
func fetchMovements(ctx context.Context, x *TrackedTrain, now int64, full bool) ([]Stop, error) {
	b, e := xmlFetch(ctx, "getTrainMovementsXML", url.Values{"TrainId": {x.Code}, "TrainDate": {x.Date}})
	if e != nil {
		return nil, e
	}
	return parseMovementRoute(b, x, now, full)
}
func (s *Store) poll(ctx context.Context) {
	started := time.Now()
	s.pollSequence++
	if s.boardStatus == nil {
		s.boardStatus = make(map[string]FeedStatus)
	}
	t := s.tracker
	type boardResult struct {
		code      string
		rows      []Row
		cancelled []string
		err       error
	}
	bc := make(chan boardResult, len(stations))
	for k := range stations {
		go func(code string) { r, cs, e := fetch(ctx, code); bc <- boardResult{code, r, cs, e} }(k)
	}
	type curResult struct {
		rows []Current
		err  error
	}
	cc := make(chan curResult, 1)
	go func() { r, e := fetchCurrent(ctx); cc <- curResult{r, e} }()
	rows := []Row{}
	var cancelled []string
	good, errs := []string{}, []string{}
	for range stations {
		r := <-bc
		s.boardStatus[r.code] = s.boardStatus[r.code].observe(time.Now().Unix(), len(r.rows), r.err)
		if r.err != nil {
			errs = append(errs, r.code+": "+r.err.Error())
		} else {
			good = append(good, r.code)
			rows = append(rows, r.rows...)
			cancelled = append(cancelled, r.cancelled...)
		}
	}
	cur := <-cc
	s.currentStatus = s.currentStatus.observe(time.Now().Unix(), len(cur.rows), cur.err)
	now := time.Now().Unix()
	t.evict(now)
	t.reconcileBoards(rows, good, now)
	if cur.err == nil {
		t.ingestCurrent(cur.rows, now)
	} else {
		errs = append(errs, "current trains: "+cur.err.Error())
	}
	t.Stats.CurrentFeed = cur.err == nil
	// Bounded number of requests and concurrency. Oldest attempted service first.
	var candidates []*TrackedTrain
	// A total primary-feed timeout is not a reason to run another full
	// batch against the same upstream before the next refresh.
	if len(good) != 0 || cur.err == nil {
		candidates = t.candidates(now, detailBudget())
	}
	type detailResult struct {
		x     *TrackedTrain
		stops []Stop
		err   error
	}
	dc := make(chan detailResult, len(candidates))
	sem := make(chan struct{}, 4)
	for _, x := range candidates {
		x.LastAttempt = now
		go func(x *TrackedTrain) {
			sem <- struct{}{}
			r, e := fetchMovements(ctx, x, now, s.cw31 != nil)
			<-sem
			dc <- detailResult{x, r, e}
		}(x)
	}
	for range candidates {
		r := <-dc
		r.x.DetailStatus = r.x.DetailStatus.observe(time.Now().Unix(), len(r.stops), r.err)
		if r.err != nil {
			errs = append(errs, "movement "+r.x.Code+": "+r.err.Error())
			continue
		}
		if s.cw31 == nil {
			t.ingestDetail(r.x, r.stops, now)
		} else {
			var corridor, schedule []Stop
			for _, st := range r.stops {
				if _, ok := stations[st.Code]; ok {
					corridor = append(corridor, st)
				}
				schedule = append(schedule, Stop{Code: st.Code, Order: st.Order, Kind: st.Kind,
					ScheduledA: st.ScheduledA, ScheduledD: st.ScheduledD})
			}
			if len(schedule) > 0 {
				r.x.RouteSchedule = schedule
			}
			t.ingestDetail(r.x, corridor, now)
		}
	}
	now = time.Now().Unix()
	t.Stats.MovementRequests = len(candidates)
	pred, stats := t.predictions(now)
	stats.CarriedProjections = s.carryProjections(pred, t, now, len(good) != 0)
	if len(good) != 0 {
		stats.FollowCrossingAdjusted = t.constrainCrossingOrder(pred, now)
		stats.ApproachCandidateAdjustments, stats.ApproachCandidateValidation =
			s.approach.evaluate(pred, now, len(good) == len(stations) && cur.err == nil, t.CrossingOrder)
	}
	windows := map[string][]Window{}
	s.mu.RLock()
	previous := s.snap
	s.mu.RUnlock()
	canUsePrevious := previous.Fetched > 0 && previous.Mode != "unavailable" && now-previous.Fetched <= snapshotFresh
	for _, c := range crossings {
		if canUsePrevious && len(good) != 0 && len(t.CrossingConflicts[c.ID]) != 0 {
			windows[c.ID] = disruptionContinuity(c, pred[c.ID], previous.Windows[c.ID], t.CrossingConflicts[c.ID], t.Trains, now)
		} else {
			windows[c.ID] = disruptions(c, pred[c.ID], now)
		}
	}
	mode := feedMode(len(good), stats)
	sort.Strings(good)
	sort.Strings(errs)
	snap := Snapshot{Fetched: now, Mode: mode, Boards: good, Errors: errs, Crossings: crossings, Windows: windows, Stats: stats}
	snap.Version = version
	snap.CrossingConflicts = t.CrossingConflicts
	snap.TimingPending = s.rememberTiming(pred, t.CrossingConflicts, t.Trains, t.LastPlans, now)
	snap.Reasons = qualityReasons(snap)
	diag := diagnostic(snap, t, s.boardStatus, s.currentStatus, started, s.pollSequence)
	if s.cw31 != nil {
		snap.ForecastModel = "cw3.1"
		snap.ValidatedGateCycles = true
		snap.TimingPending = nil
		snap.CrossingConflicts = nil
		routes := map[string][]Stop{}
		for id, tr := range t.Trains {
			if len(tr.RouteSchedule) > 0 {
				routes[id] = tr.RouteSchedule
			}
		}
		request := cw31Request{Epoch: now, Available: !primaryFeedInterrupted(snap) && (len(rows) > 0 || len(cur.rows) > 0),
			Trains: diag.Trains, Routes: routes, Cancelled: cancelled}
		input := forecastInputDiagnostic(request)
		v, err := s.cw31.predict(ctx, request)
		if err != nil || !v.Available {
			snap.Mode = "unavailable"
			snap.Windows = nil
			snap.Reasons = append(snap.Reasons, Reason{"cw31_unavailable", "No current road forecast", 0})
			if err != nil {
				log.Printf("cw3.1 forecast: %v", err)
			}
		} else {
			snap.Windows = v.Windows
		}
		diag = diagnostic(snap, t, s.boardStatus, s.currentStatus, started, s.pollSequence)
		diag.ForecastInput = input
	}
	s.publishSnapshot(snap, diag)
}

// publishSnapshot is the exact accepted poll publication path.
func (s *Store) publishSnapshot(snap Snapshot, diag DiagnosticSnapshot) {
	s.mu.Lock()
	if snap.ForecastModel == "cw3.1" && snap.Mode == "unavailable" {
		s.lastUsable = Snapshot{}
	}
	s.snap = snap
	if snap.Mode == "live" || snap.Mode == "degraded" {
		s.lastUsable = snap
	}
	s.diag = diag
	// Seed reports only from the forecast that would actually be displayed
	// for this completed poll. Cached/unavailable output is not eligible.
	published := forecastForDisplay(s.snap, s.lastUsable, snap.Fetched)
	s.mu.Unlock()
	s.reports.remember(published, snap.Fetched)
}

// Missing optional per-train details are not a primary feed outage.
func feedMode(good int, stats TrackerStats) string {
	switch {
	case good == 0:
		return "unavailable"
	case good < len(stations) || !stats.CurrentFeed || stats.Tracked >= maxTracked:
		return "partial"
	case stats.MovementFresh < stats.MovementNeeded || stats.Stale > 0:
		return "degraded"
	default:
		return "live"
	}
}
