package native

import (
	"sort"
	"strings"
	"testing"
	"time"
)

// Invented polls on the Dec 8 history routes: no captured positions, train IDs or witness data.
// A running southbound DART (E241) is due at Connolly in ten minutes; five other southbound DARTs
// are listed on the Connolly board.
type positionLossFixture struct {
	e        *Engine
	probe    *Day
	n        float64
	expected int64 // the boards' expected Connolly arrival for E241, two minutes late
	others   []string
}

const positionLossTarget = "E241|08 Dec 2026"

func newPositionLossFixture(t *testing.T) positionLossFixture {
	t.Helper()
	e, err := NewEngine()
	if err != nil {
		t.Fatal(err)
	}
	probe, err := NewDay("2026-12-08", e.history)
	if err != nil {
		t.Fatal(err)
	}
	target := probe.Routes["E241"]
	if target.Schedule["CNLLY"][0] == 0 || target.Schedule["LDWNE"][0] == 0 || len(target.Seq) == 0 {
		t.Skip("history route for the fixture service is not available")
	}
	if _, onCorridor := ST[target.Seq[0]]; onCorridor {
		t.Skip("fixture service must start outside the corridor")
	}
	var others []string
	for _, code := range orderedKeys(probe.Routes) {
		r := probe.Routes[code]
		if code != "E241" && strings.HasPrefix(code, "E") && r.Schedule["CNLLY"][0] != 0 && len(others) < 5 {
			others = append(others, code)
		}
	}
	if len(others) < 5 {
		t.Skip("not enough history routes for the fixture")
	}
	sort.Strings(others)
	f := positionLossFixture{e: e, probe: probe, others: others}
	f.n = probe.Zero + target.Schedule["CNLLY"][0] - 600
	f.expected = f.at(target.Schedule["CNLLY"][0]) + 120
	return f
}

// boardClock formats a time on the Day's clock as the boards' source time.
func boardClock(s float64) string { return time.Unix(int64(s), 0).UTC().Format("2006-01-02T15:04:05") }

func (f positionLossFixture) at(s float64) int64 { return int64(nonzeroAdd(s, f.probe.Zero)) }

func (f positionLossFixture) stops(r Route) []Stop {
	var out []Stop
	for i, c := range r.Seq {
		if _, onCorridor := ST[c]; onCorridor {
			out = append(out, Stop{Code: c, Order: i + 1, ScheduledA: f.at(r.Schedule[c][0]), ScheduledD: f.at(r.Schedule[c][1])})
		}
	}
	return out
}

// currentRow is E241's Connolly row as listed by the boards in this poll.
func (f positionLossFixture) currentRow() Board {
	return Board{Station: "CNLLY", Seen: int64(f.n), SourceTime: boardClock(f.n - 10), ExpectedArrival: f.expected, ExpectedDeparture: f.expected + 60}
}

// poll lists E241 with the given board rows and the five other trains on the Connolly board.
// othersPlaced gives the others a board position and coordinates in this poll. olderPositions adds,
// for each of them, a row from before the loss began that is no longer listed but still carries
// the position it had then.
func (f positionLossFixture) poll(target []Board, othersPlaced, olderPositions bool) []Train {
	trains := []Train{{ID: positionLossTarget, Code: "E241", Direction: "S", CurrentStatus: "R", Stops: f.stops(f.probe.Routes["E241"]), Boards: target}}
	for _, code := range f.others {
		r := f.probe.Routes[code]
		row := Board{Station: "CNLLY", Seen: int64(f.n), SourceTime: boardClock(f.n - 10), ExpectedArrival: f.at(r.Schedule["CNLLY"][0])}
		tr := Train{ID: code + "|08 Dec 2026", Code: code, Direction: "S", CurrentStatus: "R", Stops: f.stops(r)}
		if othersPlaced {
			tr.ReportedLat = 53.37
			row.LastLocation = "Departed Killester"
		}
		tr.Boards = []Board{row}
		if olderPositions {
			tr.Boards = append(tr.Boards, Board{Station: "PERSE", Seen: int64(f.n - 900), SourceTime: boardClock(f.n - 905),
				LastLocation: "Departed Killester", ExpectedArrival: f.at(r.Schedule["PERSE"][0])})
		}
		trains = append(trains, tr)
	}
	return trains
}

func (f positionLossFixture) day(t *testing.T, trains []Train) *Day {
	t.Helper()
	d, err := NewDay("2026-12-08", f.e.history)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Ingest(f.n, trains, nil, 0); err != nil {
		t.Fatal(err)
	}
	return d
}

// A train with no coordinates and no board position is suspect when others are placed normally
// and is withheld, as before. When the feeds place almost no running train, its missing position
// says nothing about it: it is forecast from the boards' expected time at Connolly instead of
// disappearing.
func TestFeedWidePositionLossForecastsFromBoardExpectedTime(t *testing.T) {
	f := newPositionLossFixture(t)
	lansdowne := Key{Code: "cx", Event: "lansdowne"}
	if q, ok := f.day(t, f.poll([]Board{f.currentRow()}, true, false)).IssueForecast(f.n)[positionLossTarget][lansdowne]; ok {
		t.Fatalf("a lone train without any position must stay withheld while others are placed, got %v", q)
	}
	q, ok := f.day(t, f.poll([]Board{f.currentRow()}, false, false)).IssueForecast(f.n)[positionLossTarget][lansdowne]
	if !ok {
		t.Fatal("a train listed on the boards disappeared during a feed-wide position loss")
	}
	if q[0] < float64(f.expected)+240 || q[0] > float64(f.expected)+1200 {
		t.Fatalf("Lansdowne forecast %+.0f s from the boards' expected Connolly arrival, want it carried on from there", q[0]-float64(f.expected))
	}
}

// The expected time comes only from rows the boards listed within the last five minutes: seen by the
// app and stamped by the provider, neither after the issue. A row that dropped off the boards ten
// minutes ago, or one dated after the issue, does not start a forecast.
func TestPositionLossIgnoresOldOrMisdatedBoardRows(t *testing.T) {
	f := newPositionLossFixture(t)
	if _, src := f.day(t, f.poll([]Board{f.currentRow()}, false, false)).trainForecast(f.n, positionLossTarget, nil); src != "board" {
		t.Fatalf("current Connolly row: source %q, want board", src)
	}
	cases := map[string]func(*Board){
		"dropped off the boards ten minutes ago": func(b *Board) { b.Seen, b.SourceTime = int64(f.n-600), boardClock(f.n-610) },
		"seen after the issue":                   func(b *Board) { b.Seen, b.SourceTime = int64(f.n+120), boardClock(f.n+110) },
		"source time after the issue":            func(b *Board) { b.SourceTime = boardClock(f.n + 120) },
		"source time ten minutes old":            func(b *Board) { b.SourceTime = boardClock(f.n - 600) },
		"no source time":                         func(b *Board) { b.SourceTime = "" },
		"never seen":                             func(b *Board) { b.Seen = 0 },
	}
	names := make([]string, 0, len(cases))
	for name := range cases {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		row := f.currentRow()
		cases[name](&row)
		d := f.day(t, f.poll([]Board{row}, false, false))
		if !d.positionLoss {
			t.Fatalf("%s: the other trains' current rows give no position, want a position loss", name)
		}
		if _, src := d.trainForecast(f.n, positionLossTarget, nil); src == "board" {
			t.Errorf("%s: forecast started from that row", name)
		}
	}
}

// A loss that begins during the day: every train still carries rows from before it, no longer
// listed, with the positions they had then. Those say nothing about where trains are now; the
// current rows decide, and they place no one.
func TestPositionLossBeginningMidDayIsDetected(t *testing.T) {
	f := newPositionLossFixture(t)
	d := f.day(t, f.poll([]Board{f.currentRow()}, false, true))
	if !d.positionLoss {
		t.Fatal("older rows with positions hid a feed-wide position loss in the current rows")
	}
	if _, src := d.trainForecast(f.n, positionLossTarget, nil); src != "board" {
		t.Fatalf("source %q, want board", src)
	}
	if f.day(t, f.poll([]Board{f.currentRow()}, true, true)).positionLoss {
		t.Fatal("current rows place the other trains: not a position loss")
	}
}

// A train can drop off a station's board minutes before it leaves (about one row in eight in the
// Dec 8–11 captures). E241, running late, left the Connolly board three minutes ago, two minutes
// past its expected arrival there, while Tara Street still lists it: it may not have reached
// Connolly yet, so it starts at Connolly now, not at Tara Street.
func TestPositionLossKeepsTrainJustDroppedFromItsEntryBoard(t *testing.T) {
	f := newPositionLossFixture(t)
	r := f.probe.Routes["E241"]
	if r.Schedule["TARA"][0] == 0 {
		t.Skip("fixture service does not call at Tara Street")
	}
	// Four minutes behind its timetable at Connolly, so no timetable floor applies.
	f.n = f.probe.Zero + r.Schedule["CNLLY"][0] + 240
	connolly := Board{Station: "CNLLY", Seen: int64(f.n - 180), SourceTime: boardClock(f.n - 185),
		ExpectedArrival: int64(f.n - 120), ExpectedDeparture: int64(f.n - 60)}
	taraNow := Board{Station: "TARA", Seen: int64(f.n), SourceTime: boardClock(f.n - 10),
		ExpectedArrival: int64(f.n - 30), ExpectedDeparture: int64(f.n)}
	lansdowne := Key{Code: "cx", Event: "lansdowne"}
	forecast := func(rows []Board) Estimate {
		t.Helper()
		d := f.day(t, f.poll(rows, false, false))
		q, src := d.trainForecast(f.n, positionLossTarget, nil)
		if src != "board" {
			t.Fatalf("rows %v: source %q, want board", rows, src)
		}
		return q[lansdowne]
	}
	fromTara := forecast([]Board{taraNow})
	fromConnolly := forecast([]Board{connolly, taraNow})
	if fromConnolly[0] < fromTara[0]+30 {
		t.Fatalf("Lansdowne %+.0f s with the Connolly row just dropped, %+.0f s from Tara Street alone: want it later", fromConnolly[0]-f.n, fromTara[0]-f.n)
	}
}
