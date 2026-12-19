package native

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"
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
	history                      *History
	params                       map[string]map[string]float64
	theta                        float64
	date                         string
	offset                       int
	day                          *Day
	dropout                      dropoutState
	sydneyPrior, sandymountPrior sydneyPublished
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
		e.sydneyPrior, e.sandymountPrior = sydneyPublished{}, sydneyPublished{}
	}
	e.dropout.cancel(req)
	if !req.Available || len(req.Trains) == 0 {
		e.dropout.prune(req.Epoch)
		e.sydneyPrior, e.sandymountPrior = sydneyPublished{}, sydneyPublished{}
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
	type arrivalPrediction struct {
		time      float64
		available bool
	}
	arrivals := make(map[string]arrivalPrediction)
	allowed := make(map[string]map[string]bool, len(carries))
	for id, choices := range carries {
		allowed[id] = map[string]bool{}
		for cx, cap := range choices {
			if q, ok := cross[id][Key{"cx", cx}]; ok && q[0] >= n-25 && q[0] <= float64(cap+int64(req.UTCOffset))+45 {
				allowed[id][cx] = true
			}
		}
	}
	gateInput := GateInput{
		CarryCrossings: allowed,
		Issue:          n, Directions: directions, Forecasts: cross, Stamps: asOf, Over: e.params, Theta: e.theta,
		PredictArrival: func(tid string) (float64, bool) {
			if v, ok := arrivals[tid]; ok {
				return v.time, v.available
			}
			k := Key{"LDWNE", "A"}
			q, ok := day.TrainForecast(n, tid, []Key{k})[k]
			arrivals[tid] = arrivalPrediction{q[0], ok}
			return q[0], ok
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
	if err := ctx.Err(); err != nil {
		return result, err
	}
	sandymountStock := append([]GateWindow(nil), raw["sandymount"]...)
	trySandymountDepartureStart(gateInput, raw["sandymount"])
	trySandymountSouthBoardStart(n, req.UTCOffset, raw["sandymount"], byID)
	e.sandymountPrior.protect(req.Epoch, req.UTCOffset, sandymountStock, raw["sandymount"], cross, held["sandymount"], "sandymount")
	sydneyStock := append([]GateWindow(nil), raw["sydney"]...)
	trySydneyDepartureStart(gateInput, raw["sydney"], func(id string) float64 {
		key := Key{"SMONT", "D"}
		return day.TrainForecast(n, id, []Key{key})[key][0]
	})
	e.sydneyPrior.protect(req.Epoch, req.UTCOffset, sydneyStock, raw["sydney"], cross, held["sydney"], "sydney")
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
		e.sydneyPrior.remember(req.Epoch, result.Windows["sydney"])
		e.sandymountPrior.remember(req.Epoch, result.Windows["sandymount"])
		e.dropout.observe(req.Epoch, req.UTCOffset, real, result, asOf)
		day.rememberOriginWindows(n, result)
	}
	return result, err
}

// Retain the identity of already published, still-future local origins only.
func (d *Day) rememberOriginWindows(n float64, result Result) {
	next := make(map[string]originForecast)
	for _, windows := range result.Windows {
		for _, window := range windows {
			if window.Unavailable || window.Start >= result.Epoch+1800 || window.End <= result.Epoch {
				continue
			}
			for _, m := range window.Members {
				if len(d.originBoards[m.ID]) == 0 || d.cancelledOrigin[m.ID] != 0 {
					continue
				}
				seq := d.seqOf(m.ID)
				if len(seq) > 0 {
					if depart := d.sched(m.ID, seq[0])[1]; depart > n {
						next[m.ID] = originForecast{n, depart, strings.Join(seq, "|")}
					}
				}
			}
		}
	}
	d.previousOrigin = next
}

func serializeForecast(epoch int64, offset int, raw map[string][]GateWindow, held map[string]map[string]float64,
	cross map[string]map[Key]Estimate, byID map[string]Train, passage func(id, cx string) (float64, bool)) (Result, error) {
	result := Result{Epoch: epoch}
	n := float64(epoch) + float64(offset)
	wall := func(t float64) int64 { return int64(math.RoundToEven(t - float64(offset))) }
	out := make(map[string][]Window, len(CX))
	for _, cx := range CrossingOrder {
		windows := make([]Window, 0, len(raw[cx]))
		for _, w := range raw[cx] {
			if !finite(w.Start) || !finite(w.End) || w.End <= n || w.Start >= n+3600 {
				continue
			}
			a, b := wall(w.Start), wall(w.End)
			if b <= epoch {
				continue
			}
			v := Window{Start: a, End: b, Unavailable: w.Unsupported, Members: make([]Member, 0, len(w.IDs))}
			for _, id := range w.IDs {
				t, ok := byID[id]
				if !ok {
					return result, fmt.Errorf("missing train for barrier member")
				}
				p, hasPrediction := cross[id][Key{"cx", cx}]
				eta, actual := passage(id, cx)
				if !actual {
					h, heldHere := held[cx][id]
					if heldHere {
						eta = h
					} else if hasPrediction {
						eta = p[0]
					} else {
						return result, fmt.Errorf("missing ETA for barrier member")
					}
				}
				if !finite(eta) || !finite(p[2]-p[1]) {
					return result, fmt.Errorf("invalid ETA or uncertainty for barrier member")
				}
				v.Members = append(v.Members, Member{ID: id, Code: t.Code, Direction: t.Direction, Kind: t.Kind, ETA: wall(eta), Uncertainty: int64(math.RoundToEven((p[2] - p[1]) / 2))})
			}
			if b <= a {
				return result, fmt.Errorf("nonpositive barrier interval")
			}
			if len(windows) > 0 {
				prev := windows[len(windows)-1]
				gap := a - prev.End
				if gap < 0 {
					return result, fmt.Errorf("overlapping barrier intervals")
				}
				if gap >= 20 && gap <= 60 && !v.Unavailable && !prev.Unavailable {
					v.EstimatedBreakBefore = gap
				}
			}
			windows = append(windows, v)
		}
		out[cx] = windows
	}
	result.Available, result.Windows = true, out
	return result, nil
}

func finite(x float64) bool { return !math.IsNaN(x) && !math.IsInf(x, 0) }
