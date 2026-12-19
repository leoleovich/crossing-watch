package native

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

type Member struct {
	ID, Code, Direction, Kind string
	ETA, Uncertainty          int64
}

type Window struct {
	Start, End, EstimatedBreakBefore int64
	Members                          []Member
	Unavailable                      bool
}

type Result struct {
	Epoch             int64
	Available         bool
	Windows           map[string][]Window
	CarriedDirections map[string]string // internal validation only
}

type Engine struct {
	history       *History
	params        map[string]map[string]float64
	theta         float64
	date          string
	offset        int
	day           *Day
	dropout       dropoutState
	closingPrior  map[string]closingHistory
	groupingPrior groupingHistory
}

func NewEngine() (*Engine, error) {
	h, err := loadHistory()
	if err != nil {
		return nil, err
	}
	var pars struct {
		GateParams map[string]map[string]float64 `json:"gate_params"`
		Theta      float64                       `json:"theta"`
	}
	if err := json.Unmarshal(embeddedParams, &pars); err != nil {
		return nil, fmt.Errorf("forecast parameters: %w", err)
	}
	if pars.Theta <= 0 || pars.Theta >= 1 || len(pars.GateParams) == 0 {
		return nil, fmt.Errorf("invalid forecast parameters")
	}
	return &Engine{history: h, params: pars.GateParams, theta: pars.Theta}, nil
}

// Predict is used by the server's single polling loop. It retains only
// the current service day's live evidence.
func (e *Engine) Predict(ctx context.Context, req Request) (Result, error) {
	result := Result{Epoch: req.Epoch}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	n := float64(req.Epoch) + float64(req.UTCOffset)
	date := time.Unix(int64(n), 0).UTC().Format("2006-01-02")
	if e.date != date || e.offset != req.UTCOffset {
		day, err := NewDay(date, e.history)
		if err != nil {
			return result, err
		}
		e.day, e.date, e.offset = day, date, req.UTCOffset
		e.dropout = dropoutState{}
		e.closingPrior = nil
		e.groupingPrior = groupingHistory{}
	}
	e.dropout.cancel(req)
	if !req.Available || len(req.Trains) == 0 {
		e.dropout.prune(req.Epoch)
		e.closingPrior = nil
		e.groupingPrior = groupingHistory{}
		return result, nil
	}
	real := req.Trains
	trains, carries := e.dropout.restore(req)
	req.Trains = trains
	day := e.day
	day.cancelledOrigin = e.dropout.cancelled
	if err := day.Ingest(n, req.Trains, req.Routes, int64(req.UTCOffset)); err != nil {
		return result, err
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	// Compute the headway estimates for actual input before adding the
	// dropout forecasts. Stored rows must not move directly observed trains
	// in the trajectory model.
	active := day.State.ActiveIDs
	if len(carries) > 0 {
		day.State.ActiveIDs = make([]string, 0, len(real))
		for _, id := range active {
			if _, carried := carries[id]; !carried {
				day.State.ActiveIDs = append(day.State.ActiveIDs, id)
			}
		}
	}
	cross := day.IssueForecast(n)
	day.State.ActiveIDs = active
	for id := range carries {
		cross[id] = day.TrainForecast(n, id, nil)
	}
	directions := make(map[string]string, len(req.Trains))
	byID := make(map[string]Train, len(req.Trains))
	for _, t := range req.Trains {
		directions[t.ID] = day.State.Meta[t.ID].Direction
		byID[t.ID] = t
	}
	asOf := make(map[string]map[Key]float64, len(req.Trains))
	for id, events := range day.State.Stamps {
		s := make(map[Key]float64, len(events))
		for k, received := range events {
			for _, p := range received {
				if p.At <= n {
					s[k] = p.Time
				}
			}
		}
		asOf[id] = s
	}
	allowed := make(map[string]map[string]bool, len(carries))
	for id, choices := range carries {
		allowed[id] = map[string]bool{}
		for cx, cap := range choices {
			if q, ok := cross[id][Key{"cx", cx}]; ok && q[0] >= n-25 && q[0] <= float64(cap+int64(req.UTCOffset))+45 {
				allowed[id][cx] = true
			}
		}
	}
	predictEvent := memoizeForecastEvents(day, n)
	gateInput := GateInput{
		CarryCrossings: allowed,
		Issue:          n, Directions: directions, Forecasts: cross, Stamps: asOf, Over: e.params, Theta: e.theta,
		PredictEvent: func(id string, key Key) (float64, bool) {
			v, ok := predictEvent(id, key)
			return v[0], ok
		},
	}
	raw, held := GateForecast(gateInput)
	if hasCarriedConflict(raw, carries) {
		// If stale evidence cannot be reconciled, it must not blanket
		// out a supported forecast for the real trains.
		for id := range carries {
			delete(directions, id)
		}
		carries = nil
		raw, held = GateForecast(gateInput)
	}
	// Remember the stock grouping, not a restored pairing: a retry cannot
	// reinforce itself through successive refreshes.
	prior := groupingHistory{
		issue: n, windows: make(map[string][]GateWindow, len(raw)), estimates: cross, holds: held, evidence: asOf,
		trains: make(map[string]groupingTrainEvidence, len(real)),
	}
	for _, t := range real {
		prior.trains[t.ID] = groupingEvidence(t)
	}
	for cx, rows := range raw {
		prior.windows[cx] = append([]GateWindow(nil), rows...)
	}
	if len(real) == len(req.Trains) {
		if r, ok := e.groupingPrior.retry(gateInput, raw, byID); ok {
			alternative := gateInput
			alternative.joinRetry = map[string]gateJoinPair{r.crossing: r.pair}
			if w, h := GateForecast(alternative); r.accepts(w, h, gateInput) {
				raw, held = w, h
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	for _, cx := range CrossingOrder {
		stock := append([]GateWindow(nil), raw[cx]...)
		crossingProfileFor(cx).refineClosingStarts(gateInput, cx, raw[cx], byID, req.UTCOffset, held[cx], func(id string, k Key) Estimate {
			v, _ := predictEvent(id, k)
			return v
		})
		e.closingPrior[cx].protect(req.Epoch, req.UTCOffset, stock, raw[cx], cross, held[cx], cx)
	}
	result, err := serializeForecast(req.Epoch, req.UTCOffset, raw, held, cross, byID, func(id, cx string) (float64, bool) {
		return VisiblePassage(directions[id], cx, asOf[id])
	})
	if err == nil {
		for id := range carries {
			if result.CarriedDirections == nil {
				result.CarriedDirections = map[string]string{}
			}
			result.CarriedDirections[id] = directions[id]
		}
		e.closingPrior = make(map[string]closingHistory, len(CrossingOrder))
		for _, cx := range CrossingOrder {
			e.closingPrior[cx] = makeClosingHistory(req.Epoch, result.Windows[cx])
		}
		e.groupingPrior = prior
		e.dropout.observe(req.Epoch, req.UTCOffset, real, result, asOf)
		day.rememberOriginWindows(n, result)
	}
	return result, err
}

// A request only needs to compute any given train marker once. Both the
// cycle solver and supported-window refinement use this same event lookup.
func memoizeForecastEvents(day *Day, issue float64) func(string, Key) (Estimate, bool) {
	type eventKey struct {
		id     string
		marker Key
	}
	type eventValue struct {
		estimate Estimate
		found    bool
	}
	cache := make(map[eventKey]eventValue)
	return func(id string, key Key) (Estimate, bool) {
		k := eventKey{id, key}
		if v, ok := cache[k]; ok {
			return v.estimate, v.found
		}
		v, ok := day.TrainForecast(issue, id, []Key{key})[key]
		cache[k] = eventValue{v, ok}
		return v, ok
	}
}
