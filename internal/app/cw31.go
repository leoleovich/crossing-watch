package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"crossingwatch/internal/cw31/native"
)

type cw31Request struct {
	UTCOffset    int               `json:"utcOffset,omitempty"`
	Epoch        int64             `json:"epoch"`
	Available    bool              `json:"available"`
	Trains       []TrainDiagnostic `json:"trains"`
	Routes       map[string][]Stop `json:"routes,omitempty"`
	Cancelled    []string          `json:"-"`
	ExcludeCarry []string          `json:"-"`
}

type cw31Response struct {
	Epoch     int64               `json:"epoch"`
	Available bool                `json:"available"`
	Windows   map[string][]Window `json:"windows"`
}

type cw31Engine struct {
	model  *native.Engine
	resume forecastResume
}

// All predictions and live model state belong to the polling goroutine.
func newCW31(ctx context.Context) (*cw31Engine, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	model, err := native.NewEngine()
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return &cw31Engine{model: model}, nil
}

func nativeRequest(req cw31Request) native.Request {
	stops := func(src []Stop) []native.Stop {
		out := make([]native.Stop, 0, len(src))
		for _, s := range src {
			out = append(out, native.Stop{Code: s.Code, Kind: s.Kind, Order: s.Order,
				Arrival: s.Arrival, Departure: s.Departure, ScheduledA: s.ScheduledA, ScheduledD: s.ScheduledD})
		}
		return out
	}
	out := native.Request{Epoch: req.Epoch, UTCOffset: req.UTCOffset, Available: req.Available, Cancelled: req.Cancelled, ExcludeCarry: req.ExcludeCarry,
		Trains: make([]native.Train, 0, len(req.Trains)), Routes: make(map[string][]native.Stop, len(req.Routes))}
	for _, t := range req.Trains {
		v := native.Train{ID: t.ID, Code: t.Code, Direction: t.Direction, Kind: t.Kind, Origin: t.Origin, Destination: t.Destination,
			State: t.State, LastLocation: t.LastLocation, CurrentStatus: t.CurrentStatus,
			LastDetail: t.LastDetail, LastCurrent: t.LastCurrent, LastEvent: t.LastEvent, LastBoard: t.LastBoard,
			DelaySeconds: t.DelaySeconds, DwellSeconds: t.DwellSeconds, ReportedLat: t.ReportedLat, ReportedLon: t.ReportedLon,
			MovementEmpty: t.MovementEmpty, Stops: stops(t.Stops), Boards: make([]native.Board, 0, len(t.Boards))}
		for _, b := range t.Boards {
			v.Boards = append(v.Boards, native.Board{Station: b.Station, SourceTime: b.SourceTime, LastLocation: b.LastLocation,
				Seen: b.Seen, ExpectedArrival: b.ExpectedArrival, ExpectedDeparture: b.ExpectedDeparture})
		}
		out.Trains = append(out.Trains, v)
	}
	for id, r := range req.Routes {
		out.Routes[id] = stops(r)
	}
	return out
}

func nativeResponse(src native.Result) cw31Response {
	if !src.Available {
		return cw31Response{Epoch: src.Epoch}
	}
	r := cw31Response{Epoch: src.Epoch, Available: true, Windows: make(map[string][]Window, len(src.Windows))}
	for cx, ws := range src.Windows {
		out := make([]Window, 0, len(ws))
		for _, w := range ws {
			v := Window{Start: w.Start, End: w.End, RiskStart: w.Start, RiskEnd: w.End,
				EstimatedBreakBefore: w.EstimatedBreakBefore, GateForecastUnavailable: w.Unavailable}
			ts := make([]Train, 0, len(w.Members))
			for _, m := range w.Members {
				ts = append(ts, Train{ID: m.ID, Code: m.Code, Direction: m.Direction, Kind: m.Kind, ETA: m.ETA,
					Uncertainty: m.Uncertainty, Basis: "cw3.1"})
			}
			if w.Unavailable {
				v.Trains = []Train{}
				v.CandidateTrains = ts
				v.UnavailableReason = w.UnavailableReason
			} else {
				v.Trains = ts
				v.NominalCount = len(ts)
			}
			out = append(out, v)
		}
		r.Windows[cx] = out
	}
	return r
}

func (f *cw31Engine) predict(ctx context.Context, request cw31Request) (cw31Response, error) {
	request = cw31GuardConflictingMovement(request)
	request = cw31FilterCurrentOnlyGhosts(request)
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	_, request.UTCOffset = time.Unix(request.Epoch, 0).In(dublin).Zone()
	if request.Available && len(request.Trains) > 0 {
		f.tryResume(request.Epoch, request.UTCOffset)
	}
	src, err := f.model.Predict(ctx, nativeRequest(request))
	if err != nil {
		return cw31Response{}, fmt.Errorf("cw3.1: %w", err)
	}
	r := nativeResponse(src)
	if err := validateCW31WithEvidence(r, request, src.CarriedDirections, src.CorrectedDirections, src.ResolvedDirections); err != nil {
		return r, err
	}
	if r.Available {
		if err := f.saveResume(request.Epoch); err != nil {
			log.Printf("Could not save forecast restart cache: %v", err)
		}
	}
	return r, nil
}

func validateCW31(v cw31Response, req cw31Request) error {
	return validateCW31WithCarry(v, req, nil)
}

func validateCW31WithCarry(v cw31Response, req cw31Request, retained map[string]string) error {
	return validateCW31WithCorrections(v, req, retained, nil)
}
func validateCW31WithCorrections(v cw31Response, req cw31Request, retained, corrected map[string]string) error {
	return validateCW31WithEvidence(v, req, retained, corrected, nil)
}
func validateCW31WithDirections(v cw31Response, req cw31Request, retained, resolved map[string]string) error {
	return validateCW31WithEvidence(v, req, retained, nil, resolved)
}
func validateCW31WithEvidence(v cw31Response, req cw31Request, retained, corrected, resolved map[string]string) error {
	if !v.Available {
		return nil
	}
	if !req.Available || len(v.Windows) != len(crossings) {
		return errors.New("invalid cw3.1 availability")
	}
	byID := map[string]TrainDiagnostic{}
	for _, t := range req.Trains {
		byID[t.ID] = t
	}
	for id, dir := range resolved {
		known, ok := byID[id]
		if !ok || known.Direction != "" || !(dir == "N" || dir == "S") {
			return errors.New("invalid cw3.1 resolved direction")
		}
		known.Direction = dir
		byID[id] = known
	}
	for id, dir := range corrected {
		t, ok := byID[id]
		if !ok || !(dir == "N" || dir == "S") || !(t.Direction == "N" || t.Direction == "S") || dir == t.Direction {
			return errors.New("invalid cw3.1 corrected direction")
		}
		t.Direction = dir
		byID[id] = t
	}
	for id, dir := range retained {
		if _, ok := byID[id]; ok || (dir != "N" && dir != "S") {
			return errors.New("invalid cw3.1 carried identity")
		}
		byID[id] = TrainDiagnostic{ID: id, Direction: dir}
	}
	for _, c := range crossings {
		windows, ok := v.Windows[c.ID]
		if !ok {
			return fmt.Errorf("cw3.1 missing crossing %s", c.ID)
		}
		seen := map[string]bool{}
		var end int64
		previousUnavailable := false
		for i, w := range windows {
			members := w.Trains
			validCount := len(members) >= 1 && len(members) <= 2 && w.NominalCount == len(members) && len(w.CandidateTrains) == 0
			if w.GateForecastUnavailable {
				members = w.CandidateTrains
				validCount = len(members) >= 2 && len(w.Trains) == 0 && w.NominalCount == 0 && w.EstimatedBreakBefore == 0
			}
			gap := w.Start - end
			if (i > 0 && gap < 20) || w.Start >= w.End || w.End <= req.Epoch || !validCount ||
				(w.EstimatedBreakBefore != 0 && (i == 0 || previousUnavailable || gap != w.EstimatedBreakBefore || gap < 20 || gap > 60)) {
				return fmt.Errorf("invalid cw3.1 window at %s", c.ID)
			}
			for _, t := range members {
				known, ok := byID[t.ID]
				if seen[t.ID] || !ok || known.Direction != t.Direction {
					return fmt.Errorf("invalid cw3.1 train at %s", c.ID)
				}
				seen[t.ID] = true
			}
			if !w.GateForecastUnavailable && len(w.Trains) == 2 {
				a, b := w.Trains[0].Direction, w.Trains[1].Direction
				if !((a == "N" && b == "S") || (a == "S" && b == "N")) {
					return fmt.Errorf("invalid cw3.1 cycle direction at %s", c.ID)
				}
			}
			end, previousUnavailable = w.End, w.GateForecastUnavailable
		}
	}
	return nil
}
