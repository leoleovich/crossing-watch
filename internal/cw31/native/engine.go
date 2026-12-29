package native

import (
	"context"
	"time"

	"crossingwatch/internal/cw31/history"
)

type Member struct {
	ID, Code, Direction, Kind string
	ETA, Uncertainty          int64
}

type Window struct {
	Start, End, EstimatedBreakBefore int64
	Members                          []Member
	Unavailable                      bool
	UnavailableReason                string // the gate rule that withheld an unavailable span (diagnostics)
}

type Result struct {
	Epoch               int64
	Available           bool
	Windows             map[string][]Window
	CarriedDirections   map[string]string // internal validation only
	CorrectedDirections map[string]string // independently corroborated conflicting direction fields, internal validation only
	ResolvedDirections  map[string]string // corroborated missing direction fields, internal validation only
}

type Engine struct {
	history       *history.History
	params        map[string]map[string]float64
	theta         float64
	date          string
	offset        int
	day           *Day
	dropout       dropoutState
	closingPrior  map[string]closingHistory
	groupingPrior groupingHistory
	narrowPrior   narrowHistory
}

// narrowHistory is the previous refresh's narrow-join decisions for each pair (see fitGateCyclesNarrow).
type narrowHistory struct {
	issue    float64
	decision map[string]map[gateJoinPair]narrowDecision
	joined   map[string]map[gateJoinPair]bool // opposing pairs the stock fit joined as one closure
}

func NewEngine() (*Engine, error) {
	h, err := history.Load()
	if err != nil {
		return nil, err
	}
	pars, err := history.LoadParameters()
	if err != nil {
		return nil, err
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
		e.narrowPrior = narrowHistory{}
	}
	e.dropout.cancel(req)
	if !req.Available || len(req.Trains) == 0 {
		e.dropout.prune(req.Epoch)
		e.closingPrior = nil
		e.groupingPrior = groupingHistory{}
		e.narrowPrior = narrowHistory{}
		return result, nil
	}
	req = withoutFutureBoardEvidence(req)
	req = e.day.sanitizeMovementRequest(req, n, true)
	var correctedDirections map[string]string
	req, correctedDirections = e.correctInputDirections(req)
	var resolvedDirections map[string]string
	req, resolvedDirections = e.day.resolveMissingCurrentDirections(req)
	req, resolvedDirections = e.resolveUnclassifiedDirections(req, resolvedDirections)
	var retainedDirectionTracks map[string]dropoutTrack
	req, resolvedDirections, correctedDirections, retainedDirectionTracks = e.retainDirectionFromTrack(req, resolvedDirections, correctedDirections, true)
	e.day.completeInitiallyUnknownDirections(req)
	e.repairConfirmedDirections(req)
	real := req.Trains
	// An unresolved direction must not invalidate unrelated supported trains.
	// Preserve raw actual evidence but do not forecast a direction we cannot
	// authenticate on this refresh.
	unresolved := map[string]bool{}
	for _, t := range real {
		old, known := e.day.State.Meta[t.ID]
		if !validGateDirection(t.Direction) || known && validGateDirection(old.Direction) && old.Direction != t.Direction {
			unresolved[t.ID] = true
		}
	}
	trains, carries := e.dropout.restore(req)
	req.Trains = trains
	// Carried rows may retain a value excluded on a previous real issue.
	req = e.day.sanitizeMovementRequest(req, n, false)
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
	if len(carries) > 0 || len(unresolved) > 0 {
		day.State.ActiveIDs = make([]string, 0, len(real))
		for _, id := range active {
			if _, carried := carries[id]; !carried && !unresolved[id] {
				day.State.ActiveIDs = append(day.State.ActiveIDs, id)
			}
		}
	}
	day.forwardProbe = len(carries) == 0
	day.forwardClocks = nil
	cross := day.IssueForecast(n)
	day.State.ActiveIDs = active
	for id := range carries {
		cross[id] = day.TrainForecast(n, id, nil)
		if day.coordinateStockForecast != nil {
			day.coordinateStockForecast[id] = cross[id]
		}
	}
	directions := make(map[string]string, len(req.Trains))
	byID := make(map[string]Train, len(req.Trains))
	for _, t := range req.Trains {
		if unresolved[t.ID] {
			continue
		}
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
			if q, ok := cross[id][Key{Code: "cx", Event: cx}]; ok && q[0] >= n-25 && q[0] <= float64(cap+int64(req.UTCOffset))+45 {
				allowed[id][cx] = true
			}
		}
	}
	predictEvent := memoizeForecastEvents(day, n)
	gateInput := GateInput{
		CarryCrossings:   allowed,
		closingReference: day.coordinateClosingReference,
		Issue:            n, Directions: directions, Forecasts: cross, Stamps: asOf, Over: e.params, Theta: e.theta,
		PredictEvent: func(id string, key Key) (float64, bool) {
			v, ok := predictEvent(id, key)
			return v[0], ok
		},
	}
	if e.narrowPrior.issue != 0 && n > e.narrowPrior.issue && n-e.narrowPrior.issue <= 90 {
		gateInput.narrowPrior = e.narrowPrior.decision
		gateInput.narrowJoined = e.narrowPrior.joined
	}
	raw, held, narrowStock := gateForecast(gateInput)
	forwardFit := day.forwardFit
	if hasCarriedConflict(raw, carries) {
		// If stale evidence cannot be reconciled, it must not blanket
		// out a supported forecast for the real trains.
		for id := range carries {
			delete(directions, id)
		}
		carries = nil
		raw, held, narrowStock = gateForecast(gateInput)
	}
	// A statistical board-clock correction must not remove supported
	// forecasts or create an unsupported cycle relative to the stock
	// route fit. All trains are solved together; never hide a conflict.
	if day.coordinateStockForecast != nil {
		alternative := gateInput
		alternative.Forecasts = day.coordinateStockForecast
		alternative.closingReference = nil
		stockEvent := memoizeForecastEvents(day, n)
		stockLookup := func(id string, key Key) (Estimate, bool) {
			accepted := day.coordinateAnchorEnabled[id]
			day.coordinateAnchorEnabled[id] = false
			q, ok := stockEvent(id, key)
			day.coordinateAnchorEnabled[id] = accepted
			return q, ok
		}
		alternative.PredictEvent = func(id string, k Key) (float64, bool) { q, ok := stockLookup(id, k); return q[0], ok }
		w, h, narrow := gateForecast(alternative)
		if !retryPreservesCoverage(n, req.UTCOffset, w, raw) ||
			!coordinatePreservesPassageTiming(n, alternative, gateInput, w, raw, h, held) ||
			coordinateRejectsAdjacentOnset(n, req.UTCOffset, alternative, gateInput, w, raw, h, held) {
			raw, held, narrowStock = w, h, narrow
			gateInput, cross = alternative, alternative.Forecasts
			day.coordinateAnchorEnabled = map[string]bool{}
			predictEvent = stockLookup
			forwardFit = day.forwardStockFit
		}
	}
	if forwardFit != nil && len(carries) == 0 {
		alternative := gateInput
		alternative.Forecasts = forwardFit.estimates
		day.forwardClocks = forwardFit.clocks
		altEvent := memoizeForecastEvents(day, n)
		alternative.PredictEvent = func(id string, k Key) (float64, bool) { q, ok := altEvent(id, k); return q[0], ok }
		w, h, narrow := gateForecast(alternative)
		if retryPreservesCoverage(n, req.UTCOffset, raw, w) &&
			coordinatePreservesFuturePassages(n, req.UTCOffset, gateInput, alternative, raw, w, held, h) &&
			retryPreservesActiveRoad(n, req.UTCOffset, raw, w) {
			raw, held, narrowStock = w, h, narrow
			gateInput, cross = alternative, alternative.Forecasts
			predictEvent = altEvent
			for id, exit := range forwardFit.exits {
				day.nearExitPrior[id] = exit
			}
		} else {
			day.forwardClocks = nil
		}
	}
	if len(carries) == 0 && len(day.forwardClocks) == 0 {
		if alternative, tie, ok := day.queueTieAlternative(gateInput); ok {
			w, h, narrow := gateForecast(alternative)
			a, aok := coordinateVisiblePassage(alternative, h, tie.crossing, tie.first)
			b, bok := coordinateVisiblePassage(alternative, h, tie.crossing, tie.second)
			if aok && bok && a < b &&
				queueTieHoldCost(alternative, h) <= queueTieHoldCost(gateInput, held)+30 &&
				retryPreservesCoverage(n, req.UTCOffset, raw, w) &&
				retryPreservesCoverage(n, req.UTCOffset, w, raw) &&
				coordinatePreservesFuturePassages(n, req.UTCOffset, gateInput, alternative, raw, w, held, h) &&
				coordinatePreservesFuturePassages(n, req.UTCOffset, alternative, gateInput, w, raw, h, held) &&
				retryPreservesActiveRoad(n, req.UTCOffset, raw, w) {
				raw, held, narrowStock = w, h, narrow
				gateInput, cross = alternative, alternative.Forecasts

			}
		}
	}
	if len(carries) == 0 && len(day.forwardClocks) == 0 {
		if alternative, tie, ok := day.corroboratedQueueAlternative(gateInput, raw, held); ok {
			w, h, narrow := gateForecast(alternative)
			if corroboratedOrderRepaired(gateInput, raw, w, held, h, tie) &&
				queueTieHoldCost(alternative, h) <= queueTieHoldCost(gateInput, held)+30 &&
				retryPreservesCoverage(n, req.UTCOffset, raw, w) &&
				retryPreservesCoverage(n, req.UTCOffset, w, raw) &&
				coordinatePreservesFuturePassages(n, req.UTCOffset, gateInput, alternative, raw, w, held, h) &&
				coordinatePreservesFuturePassages(n, req.UTCOffset, alternative, gateInput, w, raw, h, held) &&
				retryPreservesActiveRoad(n, req.UTCOffset, raw, w) {
				raw, held, narrowStock = w, h, narrow
				gateInput, cross = alternative, alternative.Forecasts
			}
		}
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
	e.refineGateWindows(req.Epoch, req.UTCOffset, gateInput, raw, held, byID, predictEvent)
	for _, correction := range day.expiredApproachCandidates(gateInput, raw, held, byID, req.Epoch, e.groupingPrior) {
		alternative := correction.retry(gateInput)
		w, h := GateForecast(alternative)
		e.refineGateWindows(req.Epoch, req.UTCOffset, alternative, w, h, byID, predictEvent)
		if correction.recovered(w, req.Epoch, req.UTCOffset) &&
			correction.preservesFuture(gateInput, alternative, raw, w, held, h, req.Epoch, req.UTCOffset) &&
			retryPreservesCoverage(n, req.UTCOffset, raw, w) &&
			retryPreservesActiveRoad(n, req.UTCOffset, raw, w) {
			raw, held, gateInput, cross = w, h, alternative, alternative.Forecasts
		}
	}

	result, err := serializeForecast(req.Epoch, req.UTCOffset, raw, held, cross, byID, func(id, cx string) (float64, bool) {
		return VisiblePassage(directions[id], cx, asOf[id])
	})
	if err == nil {
		result.CorrectedDirections = correctedDirections
		result.ResolvedDirections = resolvedDirections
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
		e.narrowPrior = narrowHistory{issue: n, decision: narrowStock, joined: joinedPairs(prior.windows)}
		e.dropout.observe(req.Epoch, req.UTCOffset, real, result, asOf)
		e.preserveRetainedDirectionTracks(retainedDirectionTracks, result)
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

// Apply the same refinements for stock and a coverage-checked retry.
func (e *Engine) refineGateWindows(epoch int64, offset int, gateInput GateInput, raw map[string][]GateWindow, held gateTimes, byID map[string]Train, predictEvent func(string, Key) (Estimate, bool)) {
	for _, cx := range CrossingOrder {
		stock := append([]GateWindow(nil), raw[cx]...)
		crossingProfileFor(cx).refineClosingStarts(gateInput, cx, raw[cx], byID, offset, held[cx], func(id string, k Key) Estimate {
			v, _ := predictEvent(id, k)
			return v
		})
		e.closingPrior[cx].protect(epoch, offset, stock, raw[cx], gateInput.Forecasts, held[cx], cx)
		widenPairClosures(gateInput, cx, raw[cx], held[cx])
	}
	recoverActiveOpposingFollower(gateInput, raw, held, byID)
	recoverMarkerFollower(gateInput, raw, held, byID)
}
