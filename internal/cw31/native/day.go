package native

import (
	"crossingwatch/internal/cw31/trajectory"
	"fmt"

	"crossingwatch/internal/cw31/history"
	"sort"
	"strings"
	"time"
)

// The in-process forecast clock uses Dublin wall time represented as a Unix
// number, just as the frozen model did. At is availability, not event time.
type Stamp struct {
	At, Time float64
}

type BoardObservation struct {
	SourceTime   float64
	LastLocation string
}

type TrainMeta struct {
	Code, Direction, Kind, Origin, Destination string
}

type TrainState struct {
	Status          string
	Lat, LastDetail float64
	MovementEmpty   bool
}

// Schedule values in a Route are offsets from the service day's midnight.
type Route struct {
	Seq      []string
	Schedule map[string][2]float64
}

// A snapshot's boards contribute two independently selected observations:
// latest source time (even if it has no location text) and latest usable
// location text. Keep the first record when source times are tied.
type boardEvidence struct {
	Latest         float64
	LatestLocation BoardObservation
}

type BoardIssue struct {
	At   float64
	IDs  []string
	Rows map[string]boardEvidence
}

type State struct {
	ActiveIDs []string
	Current   map[string]TrainState
	Meta      map[string]TrainMeta
	Boards    []BoardIssue
	Schedule  map[string]map[string][2]float64
	KindOrder map[string][]string
	Stamps    map[string]map[Key][]Stamp
	StampIDs  []string
}

func NewState() *State {
	s := &State{}
	s.init()
	return s
}

func (s *State) init() {
	if s.Current == nil {
		s.Current = make(map[string]TrainState)
	}
	if s.Meta == nil {
		s.Meta = make(map[string]TrainMeta)
	}
	if s.Schedule == nil {
		s.Schedule = make(map[string]map[string][2]float64)
	}
	if s.KindOrder == nil {
		s.KindOrder = make(map[string][]string)
	}
	if s.Stamps == nil {
		s.Stamps = make(map[string]map[Key][]Stamp)
	}
}

type Day struct {
	State               *State
	Routes              map[string]Route
	Zero                float64
	HistoryDates        []string
	forecaster          *Forecaster
	same                *sameDay
	names               map[string]string
	originLag           map[[2]string][]float64
	entryMemo           map[string]entryEst // per-issue entry estimates (see entryEstimate)
	entryMemoAt         float64
	lastEntries         map[string]entryEst
	originBoards        map[string][]Board // current issue only; timetable corroboration, not progress
	issueBoards         map[string][]Board // current issue only; each train's rows the boards listed recently
	positionLoss        bool               // current issue: the boards give most running trains no position
	coordinateLoss      bool               // current issue: most running trains report no coordinates
	boardOffset         int64
	cancelledOrigin     map[string]int64 // exact-service cancellation records owned by engine
	previousOrigin      map[string]originForecast
	nearExitPrior       map[string]nearExitEstimate
	nearExitCorrections map[nearExitBoardKey]float64
}

func NewDay(date string, history *history.History, states ...*State) (*Day, error) {
	current, err := time.Parse(time.DateOnly, date)
	if err != nil {
		return nil, err
	}
	if history == nil {
		return nil, fmt.Errorf("missing public movement history")
	}
	weekday := func(t time.Time) bool {
		return t.Weekday() != time.Saturday && t.Weekday() != time.Sunday
	}
	d := &Day{
		Routes: make(map[string]Route), Zero: float64(current.Unix()),
		names: history.Names, originLag: make(map[[2]string][]float64),
	}
	if len(states) > 0 && states[0] != nil {
		d.State = states[0]
		d.State.init()
	} else {
		d.State = NewState()
	}
	dates := make([]string, 0, len(history.Dates))
	for _, prev := range history.Dates {
		if prev >= date {
			continue
		}
		when, err := time.Parse(time.DateOnly, prev)
		if err != nil {
			return nil, err
		}
		if !weekday(current) || weekday(when) {
			dates = append(dates, prev)
		}
	}
	sort.Strings(dates)
	if len(dates) > 26 {
		dates = dates[len(dates)-26:]
	}
	var trips []*Trip
	routeRank := map[string]int{}
	for _, prev := range dates {
		hist, err := history.Day(prev)
		if err != nil {
			return nil, err
		}
		if len(hist) == 0 {
			continue
		}
		d.HistoryDates = append(d.HistoryDates, prev)
		when, _ := time.Parse(time.DateOnly, prev) // checked when choosing dates above
		midnight := float64(when.Unix())
		for _, train := range hist {
			route := Route{Seq: make([]string, 0, len(train.Stops)), Schedule: make(map[string][2]float64, len(train.Stops))}
			ev := make(map[Key]float64, len(train.Stops)*2)
			origins := make(map[string]bool, len(train.Stops))
			for _, stop := range train.Stops {
				c := stop.Code
				route.Seq = append(route.Seq, c)
				route.Schedule[c] = [2]float64{nonzeroSub(stop.ScheduledA, midnight), nonzeroSub(stop.ScheduledD, midnight)}
				if stop.Arrival != 0 {
					ev[Key{Code: c, Event: "A"}] = stop.Arrival
				}
				if stop.Departure != 0 {
					ev[Key{Code: c, Event: "D"}] = stop.Departure
					if stop.ScheduledD != 0 && !origins[c] {
						key := [2]string{train.Code, c}
						d.originLag[key] = append(d.originLag[key], stop.Departure-stop.ScheduledD)
						origins[c] = true
					}
				}
			}
			rank := timetableDayRank(current, when)
			if rank >= routeRank[train.Code] {
				d.Routes[train.Code] = route
				routeRank[train.Code] = rank
			}
			if train.Direction != "" && len(ev) >= 4 {
				trips = append(trips, trajectory.NewTrip(train.ID, train.Direction, trainKind(train.Code), route.Seq, ev, nil))
			}
		}
	}
	if len(d.HistoryDates) < 10 {
		return nil, fmt.Errorf("not enough public movement history")
	}
	d.forecaster = trajectory.NewForecaster(trips)
	return d, nil
}

func nonzeroSub(t, x float64) float64 {
	if t == 0 {
		return 0
	}
	return t - x
}

func firstNonzero(a, b float64) float64 {
	if a != 0 {
		return a
	}
	return b
}

func serviceCode(id string) string {
	code, _, _ := strings.Cut(id, "|")
	return code
}

func trainKind(code string) string {
	if strings.HasPrefix(code, "E") {
		return "DART"
	}
	return "other"
}

// Weekday service codes can be reused for a different weekend route. Prefer
// the most recent matching service-day timetable, with other history as fallback.
func timetableDayRank(current, historical time.Time) int {
	weekend := func(t time.Time) bool { return t.Weekday() == time.Saturday || t.Weekday() == time.Sunday }
	if !weekend(current) || !weekend(historical) {
		return 0
	}
	if current.Weekday() == historical.Weekday() {
		return 2
	}
	return 1
}
