package app

import (
	"sort"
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
