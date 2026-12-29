package app

import (
	"encoding/json"
	"net/http"
	"sort"
	"strings"
	"time"
)

const version = "1.0.33"
const snapshotFresh = 120 // seconds; matches the UI

// Feed observations record transport/parsing results, not confirmed source freshness.
// A successful empty response is distinct from a failed request.
type FeedStatus struct {
	LastAttempt         int64  `json:"lastAttempt"`
	LastSuccess         int64  `json:"lastSuccess,omitempty"`
	Rows                int    `json:"rows"`
	OK                  bool   `json:"ok"`
	Error               string `json:"error,omitempty"`
	ConsecutiveFailures int    `json:"consecutiveFailures"`
}

func (f FeedStatus) observe(at int64, rows int, err error) FeedStatus {
	f.LastAttempt = at
	f.OK = err == nil
	if err != nil {
		f.Error = err.Error()
		f.ConsecutiveFailures++
		return f
	}
	f.LastSuccess = at
	f.Rows = rows
	f.Error = ""
	f.ConsecutiveFailures = 0
	return f
}

type Reason struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Count   int    `json:"count,omitempty"`
}
type BoardObservation struct {
	Station           string `json:"station"`
	Seen              int64  `json:"seen"`
	ExpectedArrival   int64  `json:"expectedArrival"`
	ExpectedDeparture int64  `json:"expectedDeparture"`
	SourceTime        string `json:"sourceTime,omitempty"`
	LastLocation      string `json:"lastLocation,omitempty"`
	Status            string `json:"status,omitempty"`
}
type TrainDiagnostic struct {
	ID             string             `json:"id"`
	Code           string             `json:"code"`
	Direction      string             `json:"direction"`
	Kind           string             `json:"kind"`
	Origin         string             `json:"origin"`
	Destination    string             `json:"destination"`
	State          string             `json:"state"`
	LastSeen       int64              `json:"lastSeen"`
	LastBoard      int64              `json:"lastBoard"`
	LastCurrent    int64              `json:"lastCurrent"`
	LastEvent      int64              `json:"lastEvent"`
	LastLocation   string             `json:"lastLocation,omitempty"`
	DelaySeconds   int64              `json:"delaySeconds"`
	DwellSeconds   int64              `json:"dwellSeconds"`
	Ahead          string             `json:"ahead,omitempty"`
	MovementNeeded bool               `json:"movementNeeded"`
	MovementFresh  bool               `json:"movementFresh"`
	MovementEmpty  bool               `json:"movementEmpty"`
	LastDetail     int64              `json:"lastDetail"`
	Movement       FeedStatus         `json:"movement"`
	ReportedLat    float64            `json:"reportedLat,omitempty"`
	ReportedLon    float64            `json:"reportedLon,omitempty"`
	CurrentStatus  string             `json:"currentStatus,omitempty"`
	Boards         []BoardObservation `json:"boards,omitempty"`
	Stops          []Stop             `json:"stops,omitempty"`
	Plan           []ForecastStop     `json:"plan,omitempty"`
}

// ForecastInputDiagnostic is the request metadata needed to replay the current
// poll using the existing train diagnostics. It contains only operator timetable
// data and cancellation identities, not user observations or model internals.
// Expose it only in the existing bundle view.
type ForecastInputDiagnostic struct {
	Epoch     int64                            `json:"epoch"`
	Available bool                             `json:"available"`
	Routes    map[string][]RouteStopDiagnostic `json:"routes,omitempty"`
	Cancelled []string                         `json:"cancelled,omitempty"`
}

type RouteStopDiagnostic struct {
	Code       string `json:"code"`
	Order      int    `json:"order"`
	Kind       string `json:"kind"`
	ScheduledA int64  `json:"scheduledA,omitempty"`
	ScheduledD int64  `json:"scheduledD,omitempty"`
}

func forecastInputDiagnostic(req cw31Request) *ForecastInputDiagnostic {
	v := &ForecastInputDiagnostic{Epoch: req.Epoch, Available: req.Available, Cancelled: append([]string(nil), req.Cancelled...)}
	if len(req.Routes) != 0 {
		v.Routes = make(map[string][]RouteStopDiagnostic, len(req.Routes))
		for id, route := range req.Routes {
			if len(route) == 0 {
				continue
			}
			stops := make([]RouteStopDiagnostic, 0, len(route))
			for _, stop := range route {
				stops = append(stops, RouteStopDiagnostic{Code: stop.Code, Order: stop.Order, Kind: stop.Kind, ScheduledA: stop.ScheduledA, ScheduledD: stop.ScheduledD})
			}
			v.Routes[id] = stops
		}
	}
	return v
}

type DiagnosticSnapshot struct {
	Version             string                   `json:"version"`
	Poll                uint64                   `json:"poll"`
	PollStarted         int64                    `json:"pollStarted"`
	Fetched             int64                    `json:"fetched"`
	PollDurationMS      int64                    `json:"pollDurationMs"`
	PollIntervalSeconds int64                    `json:"pollIntervalSeconds"`
	MovementBudget      int                      `json:"movementBudget"`
	Mode                string                   `json:"mode"`
	Reasons             []Reason                 `json:"reasons"`
	Boards              map[string]FeedStatus    `json:"boards"`
	Current             FeedStatus               `json:"current"`
	Metrics             TrackerStats             `json:"metrics"`
	Errors              []string                 `json:"errors"`
	TrainStates         map[string]int           `json:"trainStates"`
	Trains              []TrainDiagnostic        `json:"-"`
	ForecastInput       *ForecastInputDiagnostic `json:"-"`
	Crossings           []CrossingDiagnostic     `json:"crossings"`
}
type CrossingDiagnostic struct {
	ID                string   `json:"id"`
	Name              string   `json:"name"`
	Windows           int      `json:"windows"`
	MaxTrainsPerCycle int      `json:"maxTrainsPerCycle"`
	UnresolvedTrains  []string `json:"unresolvedTrains,omitempty"`
	LeadSeconds       int64    `json:"leadSeconds"`
	ReleaseSeconds    int64    `json:"releaseSeconds"`
}

func qualityReasons(s Snapshot) []Reason {
	r := []Reason{}
	if len(s.Boards) < len(stations) {
		r = append(r, Reason{"station_boards_missing", "Station boards failed or were rejected in this poll", len(stations) - len(s.Boards)})
	}
	if !s.Stats.CurrentFeed {
		r = append(r, Reason{"current_feed_failed", "Current-trains request failed", 0})
	}
	if n := s.Stats.MovementNeeded - s.Stats.MovementFresh; n > 0 {
		r = append(r, Reason{"movement_coverage_incomplete", "Relevant trains lack recent nonempty movement data (rotation, empty response or failure)", n})
	}
	if s.Stats.Stale > 0 {
		r = append(r, Reason{"stale_trains", "Some tracked trains have stale observations; affected crossings are flagged separately", s.Stats.Stale})
	}
	if s.Stats.Tracked >= maxTracked {
		r = append(r, Reason{"tracker_capacity", "Tracker reached its configured capacity", s.Stats.Tracked})
	}
	return r
}
func diagnostic(s Snapshot, t *Tracker, boards map[string]FeedStatus, current FeedStatus, started time.Time, seq uint64) DiagnosticSnapshot {
	// Copy data at publication; HTTP handlers never read mutable tracker objects.
	d := DiagnosticSnapshot{Version: version, Poll: seq, PollStarted: started.Unix(), Fetched: s.Fetched, PollDurationMS: time.Since(started).Milliseconds(), PollIntervalSeconds: int64(pollInterval() / time.Second), MovementBudget: detailBudget(), Mode: s.Mode, Reasons: qualityReasons(s), Boards: map[string]FeedStatus{}, Current: current, Metrics: s.Stats, Errors: append([]string{}, s.Errors...), TrainStates: map[string]int{}, Trains: []TrainDiagnostic{}, Crossings: []CrossingDiagnostic{}}
	for k, v := range boards {
		d.Boards[k] = v
	}
	for _, x := range t.Trains {
		v := TrainDiagnostic{ID: x.ID, Code: x.Code, Direction: x.Direction, Kind: x.Kind, Origin: x.Origin, Destination: x.Destination, State: x.State, LastSeen: x.LastSeen, LastBoard: x.LastBoard, LastCurrent: x.LastCurrent, LastEvent: x.LastEvent, LastLocation: x.LastLocation, DelaySeconds: x.Delay, DwellSeconds: x.Dwell, Ahead: x.Ahead, MovementNeeded: x.needsDetails(s.Fetched), MovementFresh: x.LastDetail > 0 && s.Fetched-x.LastDetail <= detailFresh && !x.DetailEmpty, MovementEmpty: x.DetailEmpty, LastDetail: x.LastDetail, Movement: x.DetailStatus, ReportedLat: x.ReportedLat, ReportedLon: x.ReportedLon, CurrentStatus: x.CurrentStatus, Stops: x.ordered(), Plan: append([]ForecastStop(nil), t.LastPlans[x.ID]...)}
		for k, b := range x.Board {
			v.Boards = append(v.Boards, BoardObservation{k, x.BoardSeen[k], b.A, b.D, b.ServerTime, b.LastLocation, b.Status})
		}
		sort.Slice(v.Boards, func(i, j int) bool { return v.Boards[i].Station < v.Boards[j].Station })
		d.TrainStates[x.State]++
		d.Trains = append(d.Trains, v)
	}
	sort.Slice(d.Trains, func(i, j int) bool { return d.Trains[i].ID < d.Trains[j].ID })
	for _, c := range crossings {
		v := CrossingDiagnostic{ID: c.ID, Name: c.Name, Windows: len(s.Windows[c.ID]), LeadSeconds: c.Lead, ReleaseSeconds: releaseEstimate, UnresolvedTrains: append([]string(nil), s.CrossingConflicts[c.ID]...)}
		for _, w := range s.Windows[c.ID] {
			if w.GateForecastUnavailable {
				for _, train := range w.CandidateTrains {
					v.UnresolvedTrains = append(v.UnresolvedTrains, train.ID)
				}
			} else {
				v.MaxTrainsPerCycle = max(v.MaxTrainsPerCycle, len(w.Trains))
			}
		}
		d.Crossings = append(d.Crossings, v)
	}
	return d
}
func (s *Store) debugHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	respond := func(status int, v any) {
		w.WriteHeader(status)
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		_ = enc.Encode(v)
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		respond(405, map[string]string{"error": "method not allowed"})
		return
	}
	now := s.nowSeconds()
	s.mu.RLock()
	d, snap := s.diag, forecastForDisplay(s.snap, s.lastUsable, now)
	s.mu.RUnlock()
	age := int64(-1)
	mode := d.Mode
	if d.Fetched == 0 {
		mode = "loading"
		d.Version = version
	} else {
		age = max(0, now-d.Fetched)
		if age >= snapshotFresh {
			mode = "stale"
		}
	}
	// Return a 200 diagnostic response even if upstream is down. The mode, age and
	// reasons indicate readiness independently of HTTP transport health.
	out := map[string]any{"schemaVersion": 1, "version": d.Version, "serverTime": now, "snapshotAgeSeconds": age, "mode": mode, "snapshotMode": snap.Mode, "predictionStatus": "estimated; no live barrier state", "links": map[string]string{"summary": "/api/debug", "bundle": "/api/debug?view=bundle", "trains": "/api/debug?view=trains", "forecast": "/api/debug?view=forecast&crossing=serpentine", "train": "/api/debug?view=train&train=TRAIN_ID", "metrics": "/api/metrics"}}
	if snap.Fetched > 0 {
		out["forecastAgeSeconds"] = max(0, now-snap.Fetched)
	}
	switch r.URL.Query().Get("view") {
	case "", "summary":
		if mode == "stale" {
			d.Reasons = append(append([]Reason{}, d.Reasons...), Reason{"snapshot_stale", "Last completed poll is too old", 0})
		}
		if mode == "loading" {
			d.Reasons = []Reason{{"initializing", "No poll has completed yet", 0}}
		}
		out["diagnostics"] = d
	case "bundle":
		out["diagnostics"] = d
		out["trains"] = d.Trains
		if d.ForecastInput != nil {
			out["forecastInput"] = d.ForecastInput
		}
		out["forecast"] = snap
		out["closureReports"] = s.reports.observations(now)
	case "trains":
		v := make([]TrainDiagnostic, 0, len(d.Trains))
		for _, x := range d.Trains {
			x.Boards = nil
			x.Stops = nil
			x.Plan = nil
			v = append(v, x)
		}
		out["trains"] = v
	case "train":
		id := r.URL.Query().Get("train")
		if id == "" {
			respond(400, map[string]string{"error": "train ID required"})
			return
		}
		for _, x := range d.Trains {
			if strings.EqualFold(x.ID, id) {
				out["train"] = x
				respond(200, out)
				return
			}
		}
		respond(404, map[string]string{"error": "train not in current snapshot"})
		return
	case "forecast":
		id := r.URL.Query().Get("crossing")
		if id == "" {
			out["windows"] = snap.Windows
			break
		}
		found := false
		for _, c := range crossings {
			if c.ID == id {
				found = true
				out["crossing"] = c
				out["conflictingTrains"] = snap.CrossingConflicts[c.ID]
				out["windows"] = snap.Windows[id]
				break
			}
		}
		if !found {
			respond(400, map[string]string{"error": "unknown crossing"})
			return
		}
	default:
		respond(400, map[string]string{"error": "unknown view"})
		return
	}
	respond(200, out)
}
