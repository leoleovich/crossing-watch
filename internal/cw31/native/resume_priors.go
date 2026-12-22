package native

// Serializable forecast state, separate from the observed public rail evidence.
// These fields are all bounded by the current service day and their own expiry.
type resumeDropout struct {
	Train  Train
	Seen   int64
	Passes map[string]int64
}
type resumeClosure struct{ Start, End, Passage int64 }
type resumeClosing struct {
	At      int64
	Windows map[string]resumeClosure
}
type resumeGroupTrain struct {
	State, Location string
	Lat, Lon        float64
	Detail          int64
}
type resumeGrouping struct {
	Issue     float64
	Windows   map[string][]GateWindow
	Estimates map[string]map[Key]Estimate
	Holds     gateTimes
	Evidence  map[string]map[Key]float64
	Trains    map[string]resumeGroupTrain
}
type resumePair struct{ First, Opposite string }
type resumeNarrow struct {
	Issue    float64
	Decision map[string]map[resumePair]narrowDecision
	Joined   map[string]map[resumePair]bool
}
type resumeEntry struct {
	Time         float64
	Entry        string
	OK           bool
	Sched        float64
	Placed, Lazy bool
	Route        string
	Carried      bool
}
type resumeOrigin struct {
	At, Departure float64
	Route         string
}
type resumeNearExit struct {
	Station                   string
	Issue, Arrival, Departure float64
}
type resumeNearCorrection struct {
	ID, Station       string
	Source, Departure float64
}
type resumePriors struct {
	Dropout     map[string]resumeDropout
	Closing     map[string]resumeClosing
	Grouping    resumeGrouping
	Narrow      resumeNarrow
	Entry       map[string]resumeEntry
	Origin      map[string]resumeOrigin
	NearExit    map[string]resumeNearExit
	Corrections []resumeNearCorrection
}

func (e *Engine) resumePriors() resumePriors {
	p := resumePriors{
		Dropout: map[string]resumeDropout{}, Closing: map[string]resumeClosing{},
		Entry: map[string]resumeEntry{}, Origin: map[string]resumeOrigin{}, NearExit: map[string]resumeNearExit{},
	}
	for id, t := range e.dropout.tracks {
		p.Dropout[id] = resumeDropout{t.train, t.seen, t.passes}
	}
	for cx, c := range e.closingPrior {
		r := resumeClosing{c.at, map[string]resumeClosure{}}
		for id, w := range c.windows {
			r.Windows[id] = resumeClosure{w.start, w.end, w.passage}
		}
		p.Closing[cx] = r
	}
	g := e.groupingPrior
	p.Grouping = resumeGrouping{g.issue, g.windows, g.estimates, g.holds, g.evidence, map[string]resumeGroupTrain{}}
	for id, t := range g.trains {
		p.Grouping.Trains[id] = resumeGroupTrain{t.state, t.location, t.lat, t.lon, t.detail}
	}
	p.Narrow = resumeNarrow{e.narrowPrior.issue, map[string]map[resumePair]narrowDecision{}, map[string]map[resumePair]bool{}}
	for cx, m := range e.narrowPrior.decision {
		p.Narrow.Decision[cx] = map[resumePair]narrowDecision{}
		for k, v := range m {
			p.Narrow.Decision[cx][resumePair{k.first, k.opposite}] = v
		}
	}
	for cx, m := range e.narrowPrior.joined {
		p.Narrow.Joined[cx] = map[resumePair]bool{}
		for k, v := range m {
			p.Narrow.Joined[cx][resumePair{k.first, k.opposite}] = v
		}
	}
	d := e.day
	for id, x := range d.lastEntries {
		p.Entry[id] = resumeEntry{x.t, x.entry, x.ok, x.sched, x.placed, x.lazy, x.route, x.carried}
	}
	for id, x := range d.previousOrigin {
		p.Origin[id] = resumeOrigin{x.at, x.departure, x.route}
	}
	for id, x := range d.nearExitPrior {
		p.NearExit[id] = resumeNearExit{x.station, x.issue, x.arrival, x.departure}
	}
	for k, v := range d.nearExitCorrections {
		p.Corrections = append(p.Corrections, resumeNearCorrection{k.id, k.station, k.source, v})
	}
	return p
}
func (e *Engine) restorePriors(p resumePriors) {
	e.dropout.tracks = map[string]dropoutTrack{}
	for id, t := range p.Dropout {
		e.dropout.tracks[id] = dropoutTrack{t.Train, t.Seen, t.Passes}
	}
	e.closingPrior = map[string]closingHistory{}
	for cx, c := range p.Closing {
		r := closingHistory{c.At, map[string]lastClosing{}}
		for id, w := range c.Windows {
			r.windows[id] = lastClosing{w.Start, w.End, w.Passage}
		}
		e.closingPrior[cx] = r
	}
	g := p.Grouping
	e.groupingPrior = groupingHistory{g.Issue, g.Windows, g.Estimates, g.Holds, g.Evidence, map[string]groupingTrainEvidence{}}
	for id, t := range g.Trains {
		e.groupingPrior.trains[id] = groupingTrainEvidence{t.State, t.Location, t.Lat, t.Lon, t.Detail}
	}
	e.narrowPrior = narrowHistory{p.Narrow.Issue, map[string]map[gateJoinPair]narrowDecision{}, map[string]map[gateJoinPair]bool{}}
	for cx, m := range p.Narrow.Decision {
		e.narrowPrior.decision[cx] = map[gateJoinPair]narrowDecision{}
		for k, v := range m {
			e.narrowPrior.decision[cx][gateJoinPair{k.First, k.Opposite}] = v
		}
	}
	for cx, m := range p.Narrow.Joined {
		e.narrowPrior.joined[cx] = map[gateJoinPair]bool{}
		for k, v := range m {
			e.narrowPrior.joined[cx][gateJoinPair{k.First, k.Opposite}] = v
		}
	}
	d := e.day
	d.lastEntries = map[string]entryEst{}
	for id, x := range p.Entry {
		d.lastEntries[id] = entryEst{x.Time, x.Entry, x.OK, x.Sched, x.Placed, x.Lazy, x.Route, x.Carried}
	}
	d.previousOrigin = map[string]originForecast{}
	for id, x := range p.Origin {
		d.previousOrigin[id] = originForecast{x.At, x.Departure, x.Route}
	}
	d.nearExitPrior = map[string]nearExitEstimate{}
	for id, x := range p.NearExit {
		d.nearExitPrior[id] = nearExitEstimate{x.Station, x.Issue, x.Arrival, x.Departure}
	}
	d.nearExitCorrections = map[nearExitBoardKey]float64{}
	for _, x := range p.Corrections {
		d.nearExitCorrections[nearExitBoardKey{x.ID, x.Station, x.Source}] = x.Departure
	}
}
