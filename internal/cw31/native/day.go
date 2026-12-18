package native

import (
	"fmt"
	"math"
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
	State           *State
	Routes          map[string]Route
	Zero            float64
	HistoryDates    []string
	forecaster      *Forecaster
	same            *sameDay
	names           map[string]string
	originLag       map[[2]string][]float64
	entryMemo       map[string]entryEst // per-issue entry estimates (see entryEstimate)
	entryMemoAt     float64
	lastEntries     map[string]entryEst
	originBoards    map[string][]Board // current issue only; timetable corroboration, not progress
	issueBoards     map[string][]Board // current issue only; each train's rows the boards listed recently
	positionLoss    bool               // current issue: the boards give most running trains no position
	coordinateLoss  bool               // current issue: most running trains report no coordinates
	boardOffset     int64
	cancelledOrigin map[string]int64 // exact-service cancellation records owned by engine
	previousOrigin  map[string]originForecast
}

func NewDay(date string, history *History, states ...*State) (*Day, error) {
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
					ev[Key{c, "A"}] = stop.Arrival
				}
				if stop.Departure != 0 {
					ev[Key{c, "D"}] = stop.Departure
					if stop.ScheduledD != 0 && !origins[c] {
						key := [2]string{train.Code, c}
						d.originLag[key] = append(d.originLag[key], stop.Departure-stop.ScheduledD)
						origins[c] = true
					}
				}
			}
			d.Routes[train.Code] = route
			if train.Direction != "" && len(ev) >= 4 {
				trips = append(trips, NewTrip(train.ID, train.Direction, trainKind(train.Code), route.Seq, ev, nil))
			}
		}
	}
	if len(d.HistoryDates) < 10 {
		return nil, fmt.Errorf("not enough public movement history")
	}
	d.forecaster = NewForecaster(trips)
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

// Ingest preserves the queue's order of issue availability and remembers only
// revisions that could actually have been seen at the current poll.
func (d *Day) Ingest(n float64, trains []Train, routes map[string][]Stop, utcOffset int64) error {
	s := d.State
	if len(s.Boards) != 0 && n <= s.Boards[len(s.Boards)-1].At {
		return fmt.Errorf("non-increasing issue clock")
	}
	wall := func(t int64) float64 {
		if t == 0 {
			return 0
		}
		return float64(t + utcOffset)
	}
	tt := append([]Train(nil), trains...)
	sort.SliceStable(tt, func(i, j int) bool { return tt[i].ID < tt[j].ID })
	s.Current = make(map[string]TrainState, len(tt))
	d.originBoards = make(map[string][]Board)
	d.issueBoards = make(map[string][]Board)
	var running, noCoordinates, listed, placed int
	d.boardOffset = utcOffset
	b := BoardIssue{At: n, IDs: make([]string, 0, len(tt)), Rows: make(map[string]boardEvidence, len(tt))}
	for _, t := range tt {
		id := t.ID
		if _, ok := s.Current[id]; !ok {
			b.IDs = append(b.IDs, id)
		}
		if _, ok := s.Meta[id]; !ok {
			s.Meta[id] = TrainMeta{t.Code, t.Direction, t.Kind, t.Origin, t.Destination}
		}
		s.Current[id] = TrainState{Status: t.CurrentStatus, Lat: t.ReportedLat, LastDetail: wall(t.LastDetail), MovementEmpty: t.MovementEmpty}
		b.Rows[id] = compactBoards(t.Boards)
		var recent []Board
		listedNow, placedNow := false, false
		for _, row := range t.Boards {
			age := d.boardRowAge(row, n)
			if age < 0 || age > boardRecentAge {
				continue
			}
			recent = append(recent, row)
			if age <= boardCurrentAge {
				listedNow = true
				placedNow = placedNow || row.LastLocation != ""
			}
		}
		if len(recent) > 0 {
			d.issueBoards[id] = recent
		}
		if t.CurrentStatus == "R" {
			running++
			if t.ReportedLat == 0 {
				noCoordinates++
			}
			if listedNow {
				listed++
				if placedNow {
					placed++
				}
			}
		}
		if len(t.Boards) > 0 && t.CurrentStatus == "" && t.State == "scheduled" && trainKind(t.Code) == "DART" {
			d.originBoards[id] = t.Boards
		}
		sched := s.Schedule[id]
		kinds := s.KindOrder[id]
		for _, stop := range t.Stops {
			c := stop.Code
			if !containsString(kinds, c) {
				kinds = append(kinds, c)
			}
			sa, sd := wall(stop.ScheduledA), wall(stop.ScheduledD)
			if sa != 0 || sd != 0 {
				if sched == nil {
					sched = make(map[string][2]float64)
				}
				sched[c] = [2]float64{firstNonzero(sa, sd), firstNonzero(sd, sa)}
			}
			for i, v := range [2]float64{wall(stop.Arrival), wall(stop.Departure)} {
				if v == 0 || v > n+5 {
					continue
				}
				target := Key{c, [2]string{"A", "D"}[i]}
				stamps := s.Stamps[id]
				if stamps == nil {
					stamps = make(map[Key][]Stamp)
					s.Stamps[id] = stamps
					s.StampIDs = append(s.StampIDs, id)
				}
				history := stamps[target]
				dupe := false
				for _, prev := range history {
					if prev.Time == v {
						dupe = true
						break
					}
				}
				if !dupe {
					stamps[target] = append(history, Stamp{n, v})
				}
			}
		}
		s.KindOrder[id] = kinds
		if sched != nil {
			s.Schedule[id] = sched
		}
		if route := routes[id]; len(route) != 0 {
			route = append([]Stop(nil), route...)
			sort.SliceStable(route, func(i, j int) bool {
				if route[i].Order == route[j].Order {
					return route[i].Code < route[j].Code
				}
				return route[i].Order < route[j].Order
			})
			r := Route{Seq: make([]string, 0, len(route)), Schedule: make(map[string][2]float64, len(route))}
			for _, stop := range route {
				c := stop.Code
				if _, ok := r.Schedule[c]; !ok {
					r.Seq = append(r.Seq, c)
				}
				r.Schedule[c] = [2]float64{nonzeroSub(wall(stop.ScheduledA), d.Zero), nonzeroSub(wall(stop.ScheduledD), d.Zero)}
			}
			d.Routes[t.Code] = r
		}
	}
	// Feed-wide losses, not one odd train. Position loss: the boards list running trains but give
	// fewer than two in five a position. Only rows listed now count (boardCurrentAge): a train keeps
	// its older rows, with the positions they had, after they drop off the boards. Coordinate loss:
	// fewer than two in five running trains report coordinates.
	// Across the Dec 8–14 captures no poll came close (at most 22% without current board text).
	d.positionLoss = listed >= positionLossMinTrains && float64(placed) < positionLossShare*float64(listed)
	d.coordinateLoss = running >= positionLossMinTrains && float64(running-noCoordinates) < positionLossShare*float64(running)
	s.ActiveIDs = b.IDs
	s.Boards = append(s.Boards, b)
	d.same = nil
	return nil
}

// Board timestamps are the same Dublin wall-clock scale as Day's issue time.
func boardSourceClock(value string) float64 {
	if len(value) < 19 {
		return 0
	}
	at, err := time.Parse("2006-01-02T15:04:05", value[:19])
	if err != nil {
		return 0
	}
	return float64(at.Unix())
}

func compactBoards(rows []Board) boardEvidence {
	e := boardEvidence{}
	for _, row := range rows {
		src := boardSourceClock(row.SourceTime)
		if src == 0 {
			continue
		}
		if e.Latest == 0 || src > e.Latest {
			e.Latest = src
		}
		if row.LastLocation != "" && (e.LatestLocation.SourceTime == 0 || src > e.LatestLocation.SourceTime) {
			e.LatestLocation = BoardObservation{SourceTime: src, LastLocation: row.LastLocation}
		}
	}
	return e
}

func containsString(seq []string, v string) bool {
	for _, c := range seq {
		if c == v {
			return true
		}
	}
	return false
}

func (d *Day) seqOf(id string) []string {
	if r, ok := d.Routes[serviceCode(id)]; ok {
		return r.Seq
	}
	seq := append([]string(nil), d.State.KindOrder[id]...)
	north := d.State.Meta[id].Direction == "N"
	sort.SliceStable(seq, func(i, j int) bool {
		if north {
			return ST[seq[i]] > ST[seq[j]]
		}
		return ST[seq[i]] < ST[seq[j]]
	})
	return seq
}

func eventPosition(seq []string, key Key) int {
	for i, c := range seq {
		if c == key.Code {
			r := 2 * i
			if key.Event == "D" {
				r++
			}
			return r
		}
	}
	return -1
}

func (d *Day) schedStep(id string, seq []string, p0, p1 int) float64 {
	r, ok := d.Routes[serviceCode(id)]
	if !ok {
		return 180
	}
	getTime := func(p int) float64 {
		ad := r.Schedule[seq[p/2]]
		return firstNonzero(ad[p%2], ad[1-p%2])
	}
	a, b := getTime(p0), getTime(p1)
	if a == 0 || b == 0 {
		return 180
	}
	return math.Max(30, b-a)
}

type boardLast struct {
	text          string
	firstReported float64
	position      int
}

type evidenceBound struct {
	at float64
	k  Key
	hi float64
}

type tripAnchorIndex struct {
	direction string
	key       Key
}

type nearTrip struct {
	time float64
	t    *Trip
}

type sameDay struct {
	ev    map[string]map[Key][]Stamp
	bound map[string][]evidenceBound
	index map[tripAnchorIndex][]nearTrip
}

// RebuildSameDay applies board transition logic to the actual issue history,
// before forming the same-day index. Board clues are kept separate from
// track-circuit stamps and thus cannot become observed gate triggers.
func (d *Day) RebuildSameDay() {
	s := d.State
	sd := &sameDay{ev: make(map[string]map[Key][]Stamp, len(s.Stamps)), bound: make(map[string][]evidenceBound), index: make(map[tripAnchorIndex][]nearTrip)}
	order := make([]string, 0, len(s.Stamps))
	ensure := func(id string) map[Key][]Stamp {
		r := sd.ev[id]
		if r == nil {
			r = make(map[Key][]Stamp)
			sd.ev[id] = r
			order = append(order, id)
		}
		return r
	}
	past := append([]string(nil), s.StampIDs...)
	if len(past) != len(s.Stamps) {
		present := make(map[string]bool)
		for _, id := range past {
			present[id] = true
		}
		for _, id := range orderedKeys(s.Stamps) {
			if !present[id] {
				past = append(past, id)
			}
		}
	}
	for _, id := range past {
		r := ensure(id)
		for key, values := range s.Stamps[id] {
			r[key] = values
		}
	}
	d.entryMemo = nil
	last := make(map[string]boardLast)
	for _, b := range s.Boards {
		for _, id := range b.IDs {
			best := b.Rows[id].LatestLocation
			if best.SourceTime == 0 {
				continue
			}
			prev, had := last[id]
			if !had {
				prev.position = -1
			}
			if had && prev.text == best.LastLocation {
				continue
			}
			kind, name, _ := strings.Cut(best.LastLocation, " ")
			code := d.names[name]
			ev := "D"
			if kind == "Arrived" {
				ev = "A"
			}
			key := Key{code, ev}
			seq := d.seqOf(id)
			pos := eventPosition(seq, key)
			if code == "" || (kind != "Arrived" && kind != "Departed") || pos < 0 {
				last[id] = boardLast{best.LastLocation, best.SourceTime, prev.position}
				continue
			}
			if prev.position >= 0 && pos <= prev.position {
				continue
			}
			fresh := !had || prev.position < 0 || best.SourceTime-prev.firstReported <= d.schedStep(id, seq, prev.position, pos)+150
			last[id] = boardLast{best.LastLocation, best.SourceTime, pos}
			if !fresh {
				sd.bound[id] = append(sd.bound[id], evidenceBound{b.At, key, best.SourceTime - 13})
				continue
			}
			r := ensure(id)
			old := r[key]
			stamped := false
			for _, v := range old {
				if v.At <= b.At {
					stamped = true
					break
				}
			}
			if !stamped {
				// Copy before modifying a slice shared with the real stamp store.
				ns := append(append([]Stamp(nil), old...), Stamp{b.At, best.SourceTime - 32})
				sort.SliceStable(ns, func(i, j int) bool {
					if ns[i].At == ns[j].At {
						return ns[i].Time < ns[j].Time
					}
					return ns[i].At < ns[j].At
				})
				r[key] = ns
			}
		}
	}
	for _, id := range order {
		ev := sd.ev[id]
		dn := s.Meta[id].Direction
		if dn != "N" && dn != "S" {
			continue
		}
		fin, known := make(map[Key]float64, len(ev)), make(map[Key]float64, len(ev))
		for key, stamps := range ev {
			if len(stamps) == 0 {
				continue
			}
			fin[key], known[key] = stamps[len(stamps)-1].Time, stamps[0].At
		}
		tr := NewTrip(id, dn, trainKind(serviceCode(id)), d.seqOf(id), fin, known)
		for key, at := range fin {
			ix := tripAnchorIndex{dn, key}
			sd.index[ix] = append(sd.index[ix], nearTrip{at, tr})
		}
	}
	for key, trips := range sd.index {
		sort.SliceStable(trips, func(i, j int) bool { return trips[i].time < trips[j].time })
		sd.index[key] = trips
	}
	d.same = sd
}

func (d *Day) anchor(id string, av float64) (Anchor, bool) {
	ev := d.same.ev[id]
	seq := d.seqOf(id)
	best := -1
	out := Anchor{}
	for key, stamps := range ev {
		pos := eventPosition(seq, key)
		if pos <= best {
			continue
		}
		for i := len(stamps) - 1; i >= 0; i-- {
			if stamps[i].At <= av {
				best, out = pos, Anchor{key.Code, key.Event, stamps[i].Time}
				break
			}
		}
	}
	return out, best >= 0
}

func (sd *sameDay) tripsNear(dn string, k Key, t, av float64) []*Trip {
	v := sd.index[tripAnchorIndex{dn, k}]
	lo := sort.Search(len(v), func(i int) bool { return v[i].time >= t-10800 })
	out := make([]*Trip, 0)
	for _, x := range v[lo:] {
		if x.time > av {
			break
		}
		if ka, ok := x.t.Known[k]; ok && ka <= av {
			out = append(out, x.t)
		}
	}
	return out
}

func (d *Day) sched(id, c string) [2]float64 {
	if v, ok := d.State.Schedule[id][c]; ok {
		return v
	}
	v := d.Routes[serviceCode(id)].Schedule[c]
	for i := range v {
		if v[i] != 0 {
			v[i] += d.Zero
		}
	}
	return v
}

func (d *Day) originLateness(code, org string, scheduled, av float64) float64 {
	need := av - scheduled - 30
	var v []float64
	for _, lag := range d.originLag[[2]string{code, org}] {
		if lag >= need {
			v = append(v, lag)
		}
	}
	if len(v) == 0 {
		return math.Max(need, 0)
	}
	sort.Float64s(v)
	return math.Max(0, v[len(v)/2])
}

// useEntryEstimate is switched off only by tests that compare against the origin estimate.
var useEntryEstimate = true

const (
	entryLatenessWindow = 3600.0 // s: same-direction lateness recorded at the entry station this recently
	entryQueueWindow    = 7200.0 // s: trains scheduled this much earlier at the entry can be queued ahead
)

type entryEst struct {
	t       float64
	entry   string
	ok      bool
	sched   float64 // scheduled time at the entry
	placed  bool    // placed by this estimate (an unseen train); otherwise recorded or anchored
	lazy    bool    // anchored outside the corridor: forecast only if a placed train queues behind it
	route   string  // service direction and route, for matching a prior estimate
	carried bool
}

// entryStation is the first station on the route that the app observes (a corridor
// station) and its scheduled arrival there.
func (d *Day) entryStation(id string, seq []string) (string, float64) {
	for _, c := range seq {
		if _, onCorridor := ST[c]; onCorridor {
			s := d.sched(id, c)
			if t := firstNonzero(s[0], s[1]); t != 0 {
				return c, t
			}
		}
	}
	return "", 0
}

// entryEstimate places a DART that has no movement evidence yet, whose route starts outside
// the observed corridor and that is due to have left its origin. The app sees no stamps before
// the corridor, so the only evidence is that the train has not been recorded at its entry
// station; without this the origin estimate restarts the whole trip at the issue time.
// If station boards are reporting same-direction DARTs before the corridor today, its silence
// means it has most likely not left, and the origin estimate is kept.
// Otherwise (for example a feed outage before the corridor) it is placed at the entry on
// schedule; if already overdue, at the median lateness of same-direction trains recorded there
// in the last hour that were at least as late, and if none were, nothing supports a late
// running train and the origin estimate is kept. Trains cannot overtake: the result is no
// earlier than the train scheduled ahead at the entry (recorded or estimated) plus the minimum
// headway at the first crossing. Long-distance services keep the origin estimate. Results are
// memoised per issue.
func (d *Day) entryEstimate(n float64, id string) (float64, string, bool) {
	if d.entryMemoAt != n || d.entryMemo == nil {
		d.entryMemo, d.entryMemoAt = d.entryEstimates(n), n
	}
	e := d.entryMemo[id]
	return e.t, e.entry, e.ok && e.placed
}

// entryEstimates computes every active train's entry estimate for issue n, then applies the
// no-overtaking queue per direction and entry station in timetable order: an unseen train is
// no earlier than the minimum headway after the latest train scheduled ahead of it there
// (within entryQueueWindow). Trains with recorded or anchored entry times are not moved.
func (d *Day) entryEstimates(n float64) map[string]entryEst {
	out := make(map[string]entryEst, len(d.State.ActiveIDs))
	groups := make(map[[2]string][]string)
	for _, id := range d.State.ActiveIDs {
		e := d.entryBase(n, id)
		out[id] = e
		if e.ok {
			k := [2]string{d.State.Meta[id].Direction, e.entry}
			groups[k] = append(groups[k], id)
		}
	}
	for k, ids := range groups {
		sort.SliceStable(ids, func(i, j int) bool {
			if out[ids[i]].sched != out[ids[j]].sched {
				return out[ids[i]].sched < out[ids[j]].sched
			}
			return ids[i] < ids[j]
		})
		h := dayHeadway[dayCrossings[0]][1]
		if k[0] == "N" {
			h = dayHeadway[dayCrossings[len(dayCrossings)-1]][0]
		}
		for i, id := range ids {
			e := out[id]
			if !e.placed {
				continue
			}
			for _, prev := range ids[:i] {
				p := out[prev]
				if !p.ok || p.sched >= e.sched || p.sched < e.sched-entryQueueWindow {
					continue
				}
				if p.lazy { // its own forecast of the entry arrival, computed once
					ek := Key{p.entry, "A"}
					fc, _ := d.trainForecast(n, prev, []Key{ek})
					q, has := fc[ek]
					p.t, p.ok, p.lazy = q[0], has, false
					out[prev] = p
					if !has {
						continue
					}
				}
				e.t = math.Max(e.t, p.t+h)
			}
			out[id] = e
		}
	}
	return out
}

// entryBase is one train's entry time before the queue: recorded at the entry, forecast from
// an anchor outside the corridor, or (for an unseen DART due to have left its origin) placed.
func (d *Day) entryBase(n float64, id string) entryEst {
	dn := d.State.Meta[id].Direction
	seq := d.seqOf(id)
	if (dn != "N" && dn != "S") || len(seq) == 0 {
		return entryEst{}
	}
	entry, se := d.entryStation(id, seq)
	if entry == "" || entry == seq[0] {
		return entryEst{}
	}
	if a, has := d.anchor(id, n); has {
		// Already anchored: its recorded entry time, or its own forecast of the entry
		// arrival while it is still outside the corridor. Used only to queue trains behind.
		if _, onCorridor := ST[a.Code]; onCorridor {
			var at float64
			for _, ev := range [2]string{"A", "D"} {
				for _, s := range d.State.Stamps[id][Key{entry, ev}] {
					if s.At <= n {
						at = s.Time
					}
				}
			}
			if at == 0 {
				return entryEst{}
			}
			return entryEst{t: at, entry: entry, ok: true, sched: se}
		}
		return entryEst{entry: entry, ok: true, sched: se, lazy: true}
	}
	if dn != "S" {
		return entryEst{} // the missing-train behavior has been validated southbound only
	}
	if trainKind(serviceCode(id)) != "DART" {
		return entryEst{} // long-distance trains run for hours unobserved: on schedule at the entry is not a safe assumption
	}
	if !d.originDue(id, seq, n) {
		return entryEst{} // not yet due to leave its origin: the origin estimate already applies
	}
	routeKey := dn + ":" + strings.Join(seq, ",")
	outside := d.boardsReportOutside(id, dn, n)
	if prior, ok := d.lastEntries[id]; ok && prior.placed &&
		prior.entry == entry && prior.sched == se && prior.route == routeKey &&
		(prior.carried || outside) {
		// Reports about other services cannot restart this one at its origin.
		// Its route and schedule still match, and it has no own movement anchor.
		// Keep the entry clock after it passes; elapsed windows expire normally.
		prior.carried = true
		return prior
	}
	if outside {
		return entryEst{}
	}
	need := n - se - 30
	late := math.Max(need, 0)
	if need > 0 {
		var v []float64
		for _, x := range d.recentEntryLateness(id, dn, entry, n) {
			if x >= need {
				v = append(v, x)
			}
		}
		if len(v) == 0 {
			return entryEst{}
		}
		sort.Float64s(v)
		late = v[len(v)/2]
	}
	return entryEst{t: math.Max(se+late, n), entry: entry, ok: true, sched: se, placed: true, route: routeKey}
}

// recentEntryLateness: lateness of other same-direction trains recorded at station c
// (exact stamps known at issue n) within the last entryLatenessWindow.
func (d *Day) recentEntryLateness(id, dn, c string, n float64) []float64 {
	var out []float64
	for _, other := range d.State.StampIDs {
		if other == id || d.State.Meta[other].Direction != dn {
			continue
		}
		s := d.sched(other, c)
		for i, ev := range [2]string{"A", "D"} {
			ref := firstNonzero(s[i], s[1-i])
			if ref == 0 {
				continue
			}
			var t float64
			for _, st := range d.State.Stamps[other][Key{c, ev}] {
				if st.At <= n {
					t = st.Time
				}
			}
			if t != 0 && t >= n-entryLatenessWindow {
				out = append(out, t-ref)
				break
			}
		}
	}
	return out
}

var dayCrossings = []string{"lansdowne", "serpentine", "sandymount", "sydney", "merrion"}
var defaultTargets = []Key{
	{"cx", "lansdowne"}, {"cx", "serpentine"}, {"cx", "sandymount"}, {"cx", "sydney"}, {"cx", "merrion"},
	{"GCDK", "A"}, {"GCDK", "D"}, {"SIDNY", "D"},
}

func (d *Day) TrainForecast(n float64, id string, targets []Key) map[Key]Estimate {
	fc, _ := d.trainForecast(n, id, targets)
	return fc
}

type originForecast struct {
	at, departure float64
	route         string
}

// How long ago the boards listed a row. The app keeps a train's older rows, with the positions
// and expected times they had, after they drop off the boards.
const (
	boardCurrentAge = 90  // s: the boards list the train now
	boardRecentAge  = 300 // s: listed recently; a train can drop off a board minutes before it leaves
)

// boardRowAge is how long before the issue the app saw a row and the provider stamped it, whichever
// is older; -1 if either is missing or after the issue.
func (d *Day) boardRowAge(row Board, n float64) float64 {
	seen := float64(row.Seen + d.boardOffset)
	source := boardSourceClock(row.SourceTime)
	if row.Seen <= 0 || seen > n || source <= 0 || source > seen {
		return -1
	}
	return math.Max(n-seen, n-source)
}

// currentBoardRow: the boards list this row now.
func (d *Day) currentBoardRow(row Board, n float64) bool {
	age := d.boardRowAge(row, n)
	return age >= 0 && age <= boardCurrentAge
}

// corroboratedLocalDeparture prevents a still-future local origin dropping solely
// because scheduled entry crossed the fifteen-minute abstention boundary. A
// forecast here remains timetable-based: it neither provides a movement anchor
// nor restarts a train from an origin it should already have left.
func (d *Day) corroboratedLocalDeparture(id, entry string, seq []string, sched map[string][2]float64, n float64) bool {
	if len(seq) < 2 || entry != seq[0] || sched[entry][1] <= n || d.cancelledOrigin[id] != 0 {
		return false
	}
	prior := d.previousOrigin[id]
	if prior.at <= 0 || n < prior.at || n-prior.at > 120 || prior.departure != sched[entry][1] ||
		prior.route != strings.Join(seq, "|") {
		return false
	}
	origin, downstream := false, false
	for _, row := range d.originBoards[id] {
		if !d.currentBoardRow(row, n) || !containsString(seq, row.Station) || row.LastLocation != "" {
			continue
		}
		if row.Station == entry {
			departure := float64(row.ExpectedDeparture + d.boardOffset)
			origin = origin || row.ExpectedDeparture > 0 && departure > n && math.Abs(departure-sched[entry][1]) <= 120
		} else if _, onCorridor := ST[row.Station]; onCorridor {
			arrival := float64(row.ExpectedArrival + d.boardOffset)
			want := sched[row.Station][0]
			downstream = downstream || row.ExpectedArrival > 0 && arrival > n && want > n && math.Abs(arrival-want) <= 120
		}
	}
	return origin && downstream
}

func (d *Day) trainForecast(n float64, id string, targets []Key) (map[Key]Estimate, string) {
	dn := d.State.Meta[id].Direction
	if dn != "N" && dn != "S" {
		return nil, ""
	}
	code := serviceCode(id)
	kind, seq := trainKind(code), d.seqOf(id)
	if len(seq) == 0 {
		return nil, ""
	}
	sched := make(map[string][2]float64, len(seq))
	for _, c := range seq {
		if v := d.sched(id, c); v != [2]float64{} {
			sched[c] = v
		}
	}
	standard := len(targets) == 0
	if standard {
		targets = defaultTargets
	}
	predict := d.forecaster.PredictTrain
	if standard && kind == "DART" && dn == "S" {
		predict = d.forecaster.predictWithNearbyDeparture
	}
	if d.same == nil {
		d.RebuildSameDay()
	}
	anchor, have := d.anchor(id, n)
	st := d.State.Current[id]
	if !have {
		org := seq[0]
		depart := sched[org][1]
		if depart == 0 {
			return nil, ""
		}
		if d.positionLoss && st.Status == "R" && d.cancelledOrigin[id] == 0 {
			// Most trains have no reported position, so a missing one says nothing about this
			// train. The boards still give its expected time at the corridor: start it there rather
			// than at its origin, and let similar trips carry it on to the crossings.
			if k, t, ok := d.boardExpectedEntry(n, id, seq); ok {
				same := d.same.tripsNear(dn, k, t, t)
				return predict(id, t, Anchor{k.Code, k.Event, t}, seq, dn, kind, sched, targets, nil, nil, same), "board"
			}
		}
		// A running train without coordinates is suspect when others report theirs. When neither
		// boards nor coordinates place most trains, it is not, and is not withheld for it.
		if (st.Status != "R" || st.Lat == 0) && st.Status != "N" && !(d.positionLoss && d.coordinateLoss && st.Status == "R" && d.cancelledOrigin[id] == 0) {
			for _, c := range seq {
				if _, onCorridor := ST[c]; onCorridor {
					if entry := sched[c][0]; entry != 0 && entry-n < 900 &&
						!d.corroboratedLocalDeparture(id, c, seq, sched, n) {
						return nil, "abstain"
					}
					break
				}
			}
		}
		if useEntryEstimate {
			if t, entry, ok := d.entryEstimate(n, id); ok {
				k := Key{entry, "A"}
				same := d.same.tripsNear(dn, k, t, t)
				return predict(id, t, Anchor{entry, "A", t}, seq, dn, kind, sched, targets, nil, nil, same), "entry"
			}
		}
		t0 := math.Max(depart+d.originLateness(code, org, depart, n), n)
		k := Key{org, "D"}
		same := d.same.tripsNear(dn, k, t0, t0)
		return predict(id, t0, Anchor{org, "D", t0}, seq, dn, kind, sched, targets, nil, nil, same), "origin"
	}
	k := Key{anchor.Code, anchor.Event}
	soft := n
	if l := len(d.State.Boards); l > 0 {
		soft = firstNonzero(d.State.Boards[l-1].Rows[id].Latest, n)
	}
	var constraints []Constraint
	if st.LastDetail != 0 && !st.MovementEmpty {
		pos := make(map[string]int, len(seq))
		for j, c := range seq {
			pos[c] = j
		}
		posA := 2 * pos[anchor.Code]
		if anchor.Event == "D" {
			posA++
		}
		for _, c := range seq {
			if _, onCorridor := ST[c]; !onCorridor {
				continue
			}
			for i, event := range [2]string{"A", "D"} {
				if 2*pos[c]+i <= posA {
					continue
				}
				tg := Key{c, event}
				seen := d.State.Stamps[id][tg]
				if len(seen) == 0 || seen[0].At > n {
					t := st.LastDetail - d.forecaster.P["move_lag"]
					constraints = append(constraints, Constraint{Key: tg, Lo: &t})
					break
				}
			}
			if len(constraints) != 0 {
				break
			}
		}
	}
	for _, b := range d.same.bound[id] {
		if b.at <= n {
			t := b.hi
			constraints = append(constraints, Constraint{Key: b.k, Hi: &t})
		}
	}
	same := d.same.tripsNear(dn, k, anchor.Time, n)
	return predict(id, n, anchor, seq, dn, kind, sched, targets, &soft, constraints, same), "event"
}

var dayHeadway = map[string][2]float64{
	"lansdowne": {162, 174}, "serpentine": {188, 183}, "sandymount": {210, 180},
	"sydney": {198, 193}, "merrion": {224, 197},
}

func (d *Day) IssueForecast(n float64) map[string]map[Key]Estimate {
	d.RebuildSameDay()
	out := make(map[string]map[Key]Estimate, len(d.State.ActiveIDs))
	progress := make(map[string]float64, len(d.State.ActiveIDs))
	for _, id := range d.State.ActiveIDs {
		fc, src := d.trainForecast(n, id, nil)
		out[id] = fc
		if len(fc) == 0 || src != "event" {
			continue
		}
		if a, ok := d.anchor(id, n); ok {
			if km, onCorridor := ST[a.Code]; onCorridor {
				sign := 1.0
				if d.State.Meta[id].Direction == "N" {
					sign = -1
				}
				if a.Event == "D" {
					km += 0.05 * sign
				}
				progress[id] = km * sign
			}
		}
	}
	type item struct {
		id string
		t  float64
	}
	for _, cx := range dayCrossings {
		key := Key{"cx", cx}
		for i, dn := range [2]string{"N", "S"} {
			var known []item
			for _, id := range d.State.ActiveIDs {
				if d.State.Meta[id].Direction != dn {
					continue
				}
				if _, hasPosition := progress[id]; !hasPosition {
					continue
				}
				if q, ok := out[id][key]; ok && q[0] >= n-120 {
					known = append(known, item{id, q[0]})
				}
			}
			// Equal progress (the same last station event, for example two trains at Connolly)
			// does not say which leaves first, and neither does the alphabetical train ID order the
			// list is kept in (it put every A or D service ahead of an E-coded DART).
			// Their own forecasts order them, so a train waiting for its timetable does not
			// hold back one that leaves before it, while the pair still keeps the headway.
			sort.SliceStable(known, func(i, j int) bool {
				pi, pj := progress[known[i].id], progress[known[j].id]
				if pi == pj {
					return known[i].t < known[j].t
				}
				return pi > pj
			})
			h := dayHeadway[cx][i]
			for j := 1; j < len(known); j++ {
				a, b := known[j-1], &known[j]
				if b.t < a.t+h && b.t-n <= 720 {
					b.t = a.t + h
					fc := out[b.id]
					q := fc[key]
					delta := b.t - q[0]
					q[0], q[1], q[2] = b.t, q[1]+delta, q[2]+delta
					fc[key] = q
				}
			}
		}
	}
	d.lastEntries = d.entryMemo
	return out
}

// originDue: the train should already have left its origin.
func (d *Day) originDue(id string, seq []string, n float64) bool {
	s := d.sched(id, seq[0])
	dep := firstNonzero(s[1], s[0])
	return dep != 0 && dep < n
}

// boardsReportOutside: another same-direction train of the same kind had a board-reported
// position outside the corridor in the last hour, so boards are reporting such trains
// before they reach the corridor.
func (d *Day) boardsReportOutside(id, dn string, n float64) bool {
	kind := trainKind(serviceCode(id))
	for other, ev := range d.same.ev {
		if other == id || d.State.Meta[other].Direction != dn || trainKind(serviceCode(other)) != kind {
			continue
		}
		for k, stamps := range ev {
			if _, onCorridor := ST[k.Code]; onCorridor {
				continue
			}
			for _, s := range stamps {
				if s.At <= n && s.At > n-entryLatenessWindow {
					return true
				}
			}
		}
	}
	return false
}

// Feed-wide position loss (see Ingest): at least this many running trains, fewer than this share placed.
const (
	positionLossMinTrains = 5
	positionLossShare     = 0.4
)

// boardExpectedEntry is the boards' own expected time at the first corridor station of the route,
// for a train that no board or coordinate places. Rows the boards listed within boardRecentAge
// count: in the Dec 8–11 captures, 12% of rows dropped off a board more than two minutes before the
// train left that station, so a train missing from a board for a few minutes may still be due
// there. A route starting in the corridor keeps its timetable departure, and an expected time more
// than an hour from the timetable is not used. A time already past (the train is overdue there) is
// taken as now.
func (d *Day) boardExpectedEntry(n float64, id string, seq []string) (Key, float64, bool) {
	rows := d.issueBoards[id]
	if len(rows) == 0 || len(seq) == 0 {
		return Key{}, 0, false
	}
	if _, onCorridor := ST[seq[0]]; onCorridor {
		return Key{}, 0, false
	}
	for _, c := range seq[1:] {
		if _, onCorridor := ST[c]; !onCorridor {
			continue
		}
		var best Board
		found := false
		for _, r := range rows {
			if r.Station == c && (r.ExpectedArrival != 0 || r.ExpectedDeparture != 0) && (!found || r.Seen > best.Seen) {
				best, found = r, true
			}
		}
		if !found {
			continue
		}
		k, at := Key{c, "A"}, best.ExpectedArrival
		if at == 0 {
			k, at = Key{c, "D"}, best.ExpectedDeparture
		}
		t := float64(at + d.boardOffset)
		s := d.sched(id, c)
		ref := firstNonzero(s[0], s[1])
		if k.Event == "D" {
			ref = firstNonzero(s[1], s[0])
		}
		if ref == 0 || math.Abs(t-ref) > 3600 {
			return Key{}, 0, false
		}
		return k, math.Max(t, n), true
	}
	return Key{}, 0, false
}
