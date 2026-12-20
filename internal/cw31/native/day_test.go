package native

import (
	"testing"
	"time"
)

func boardAt(at int64, loc string) Board {
	return Board{SourceTime: time.Unix(at, 0).UTC().Format("2006-01-02T15:04:05") + ".000", LastLocation: loc}
}

func TestDayIngestBoardStateAndTrackCircuits(t *testing.T) {
	const id = "E000|fixture"
	d := &Day{
		State: NewState(), Routes: map[string]Route{},
		names: map[string]string{"Dock": "GCDK", "Road": "LDWNE"},
	}
	route := map[string][]Stop{id: {
		{Code: "LDWNE", Order: 3, ScheduledA: 900, ScheduledD: 925},
		{Code: "GCDK", Order: 1, ScheduledA: 700, ScheduledD: 720},
		{Code: "GCDK", Order: 2, ScheduledA: 705, ScheduledD: 725},
	}}
	row := Train{
		ID: id, Code: "E000", Direction: "S", ReportedLat: 53, CurrentStatus: "R",
		Stops: []Stop{{Code: "GCDK", Arrival: 710, Departure: 806, ScheduledA: 700}},
		Boards: []Board{
			boardAt(760, "Arrived Dock"),
			boardAt(759, "Departed Dock"),
		},
	}
	if err := d.Ingest(800, []Train{row}, route, 0); err != nil {
		t.Fatal(err)
	}
	if got := d.Routes["E000"]; len(got.Seq) != 2 || got.Seq[0] != "GCDK" || got.Schedule["GCDK"][0] != 705 {
		t.Fatalf("route ordering, deduplication or final schedule: %+v", got)
	}
	if len(d.State.Stamps[id][Key{Code: "GCDK", Event: "D"}]) != 0 {
		t.Fatal("future movement stamp learned before it was available")
	}
	if got := d.State.Schedule[id]["GCDK"]; got != [2]float64{700, 700} {
		t.Fatalf("missing schedule phase must use the other phase: %v", got)
	}
	d.RebuildSameDay()
	if a, ok := d.anchor(id, 800); !ok || a != (Anchor{Code: "GCDK", Event: "A", Time: 710}) {
		t.Fatalf("real track circuit should supersede board at same location: %v %v", a, ok)
	}

	// Same board text followed by a late transition: it contributes an upper
	// bound while the last reliable track-circuit or earlier board event stays
	// the anchor.
	row.Stops = nil
	row.Boards = []Board{boardAt(960, "Arrived Dock")}
	if err := d.Ingest(980, []Train{row}, nil, 0); err != nil {
		t.Fatal(err)
	}
	row.Boards = []Board{boardAt(1020, "Departed Dock")}
	if err := d.Ingest(1030, []Train{row}, nil, 0); err != nil {
		t.Fatal(err)
	}
	d.RebuildSameDay()
	constraint := d.same.bound[id]
	if len(constraint) != 1 || constraint[0] != (evidenceBound{1030, Key{Code: "GCDK", Event: "D"}, 1007}) {
		t.Fatalf("expected late transition to be only a bound, got %+v", constraint)
	}
	if len(d.State.Stamps[id][Key{Code: "GCDK", Event: "D"}]) != 0 {
		t.Fatal("board observation became a real track circuit")
	}
	if a, _ := d.anchor(id, 1030); a.Event != "A" {
		t.Fatalf("stale departure must not replace arrival anchor: %+v", a)
	}

	row.Stops = []Stop{{Code: "GCDK", Departure: 1023}}
	row.Direction = "N" // first recorded direction is sticky on the day.
	if err := d.Ingest(1050, []Train{row}, nil, 0); err != nil {
		t.Fatal(err)
	}
	d.RebuildSameDay()
	if a, ok := d.anchor(id, 1050); !ok || a != (Anchor{Code: "GCDK", Event: "D", Time: 1023}) || d.State.Meta[id].Direction != "S" {
		t.Fatalf("revision and sticky metadata: anchor=%v direction=%q", a, d.State.Meta[id].Direction)
	}
	if err := d.Ingest(1050, []Train{row}, nil, 0); err == nil {
		t.Fatal("non-increasing issue clock accepted")
	}
}

func TestDayKeepsAsOfBoardRevisionBeforeLaterRealStamp(t *testing.T) {
	const id = "E000|fixture"
	d := &Day{
		State: NewState(), Routes: map[string]Route{"E000": {Seq: []string{"SMONT", "LDWNE"}}},
		names: map[string]string{"Park": "SMONT"},
	}
	row := Train{
		ID: id, Code: "E000", Direction: "N", CurrentStatus: "R",
		Boards: []Board{boardAt(960, "Departed Park")},
	}
	if err := d.Ingest(1000, []Train{row}, nil, 0); err != nil {
		t.Fatal(err)
	}
	row.Stops = []Stop{{Code: "SMONT", Departure: 930}}
	if err := d.Ingest(1050, []Train{row}, nil, 0); err != nil {
		t.Fatal(err)
	}
	d.RebuildSameDay()
	if got, _ := d.anchor(id, 1000); got.Time != 928 {
		t.Fatalf("early query must see only board anchor, got %+v", got)
	}
	if got, _ := d.anchor(id, 1050); got.Time != 930 {
		t.Fatalf("later query must see exact stamp, got %+v", got)
	}
}

func TestBoardCompactionPreservesLatestClockAndFirstLocationTie(t *testing.T) {
	b := []Board{
		{SourceTime: "not a clock", LastLocation: "Arrived Bogus"},
		boardAt(1000, "Departed Old"),
		boardAt(1020, ""),
		boardAt(1010, "Arrived First"),
		boardAt(1010, "Departed Second"),
	}
	e := compactBoards(b)
	if e.Latest != 1020 || e.LatestLocation != (BoardObservation{1010, "Arrived First"}) {
		t.Fatalf("latest source and latest usable location must be selected independently: %+v", e)
	}
	e = compactBoards([]Board{boardAt(1040, "")})
	if e.Latest != 1040 || e.LatestLocation != (BoardObservation{}) {
		t.Fatalf("location-free boards still supply the latest clock: %+v", e)
	}
}

func TestDayIngestConvertsOffsetButNotBoardSourceClock(t *testing.T) {
	d := &Day{Zero: 86400, State: NewState(), Routes: map[string]Route{},
		names: map[string]string{"Road": "LDWNE"}}
	const epoch, offset, id = 84000, 3600, "E000|fixture"
	// The civil service day has advanced, although UTC is before midnight.
	// The board's source time is local and already in the model's clock.
	train := Train{ID: id, Code: "E000", Direction: "N", LastDetail: epoch - 10,
		Stops:  []Stop{{Code: "LDWNE", Arrival: epoch - 20, ScheduledA: epoch - 40}},
		Boards: []Board{boardAt(epoch+offset-3, "Arrived Road")}}
	routes := map[string][]Stop{id: {{Code: "LDWNE", ScheduledA: epoch - 40}}}
	if err := d.Ingest(epoch+offset, []Train{train}, routes, offset); err != nil {
		t.Fatal(err)
	}
	if got := d.State.Current[id].LastDetail; got != epoch+offset-10 {
		t.Fatalf("offset not applied to movement fetch issue: %v", got)
	}
	if got := d.State.Stamps[id][Key{Code: "LDWNE", Event: "A"}][0]; got != (Stamp{At: epoch + offset, Time: epoch + offset - 20}) {
		t.Fatalf("offset not applied to movement event: %+v", got)
	}
	if got := d.State.Boards[0].Rows[id].Latest; got != epoch+offset-3 {
		t.Fatalf("source time already in local clock must not be shifted: %v", got)
	}
	if got := d.Routes["E000"].Schedule["LDWNE"]; got != [2]float64{epoch + offset - 40 - 86400, 0} {
		t.Fatalf("routing must store schedule relative to the local day: %v", got)
	}
}
