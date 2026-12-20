package native

import "testing"

// Southbound fixture: origin outside the corridor (MHIDE), corridor entry CNLLY.
// Times are seconds from an arbitrary midnight; Zero is 0.
func entryRoute(dep, cnlly float64) []Stop {
	return []Stop{
		{Code: "MHIDE", Order: 1, ScheduledD: int64(dep)},
		{Code: "CNLLY", Order: 2, ScheduledA: int64(cnlly), ScheduledD: int64(cnlly + 60)},
		{Code: "PERSE", Order: 3, ScheduledA: int64(cnlly + 300), ScheduledD: int64(cnlly + 330)},
		{Code: "LDWNE", Order: 4, ScheduledA: int64(cnlly + 600), ScheduledD: int64(cnlly + 630)},
	}
}

func entryTrain(id string, cnlly float64, arrived int64) Train {
	stops := []Stop{
		{Code: "CNLLY", Order: 2, ScheduledA: int64(cnlly), ScheduledD: int64(cnlly + 60), Arrival: arrived},
		{Code: "PERSE", Order: 3, ScheduledA: int64(cnlly + 300), ScheduledD: int64(cnlly + 330)},
		{Code: "LDWNE", Order: 4, ScheduledA: int64(cnlly + 600), ScheduledD: int64(cnlly + 630)},
	}
	return Train{ID: id, Code: id[:4], Direction: "S", CurrentStatus: "N", Stops: stops}
}

func entryDay(t *testing.T, n float64, trains []Train, routes map[string][]Stop) *Day {
	t.Helper()
	d := &Day{State: NewState(), Routes: map[string]Route{}, names: map[string]string{}}
	if err := d.Ingest(n, trains, routes, 0); err != nil {
		t.Fatal(err)
	}
	d.RebuildSameDay()
	return d
}

// A train with no movement record whose route starts outside the corridor has only
// not yet been seen at its corridor entry; it must not be restarted at its origin
// at the issue time (the forecast gap of the Dec 16 Serpentine incident).
func TestEntryEstimateUnseenTrainIsPlacedAtEntry(t *testing.T) {
	routes := map[string][]Stop{"E100|d": entryRoute(1000, 3000)}
	d := entryDay(t, 2000, []Train{entryTrain("E100|d", 3000, 0)}, routes)
	got, entry, ok := d.entryEstimate(2000, "E100|d")
	if !ok || entry != "CNLLY" || got != 3000 {
		t.Fatalf("not-yet-due train: got %v %q %v, want CNLLY on schedule (3000)", got, entry, ok)
	}
}

// Overdue at the entry: placed at the median lateness of same-direction trains recorded
// there in the last hour that were at least as late (a disruption), never earlier than now.
func TestEntryEstimateOverdueTrainFollowsCurrentDisruption(t *testing.T) {
	routes := map[string][]Stop{"E099|d": entryRoute(400, 2400), "E100|d": entryRoute(1000, 3000)}
	trains := []Train{entryTrain("E099|d", 2400, 3300), entryTrain("E100|d", 3000, 0)} // E099 900 s late
	d := entryDay(t, 3400, trains, routes)
	got, _, ok := d.entryEstimate(3400, "E100|d")
	if !ok || got != 3900 {
		t.Fatalf("overdue train in a disruption: got %v %v, want 3000+900", got, ok)
	}
}

// Overdue with nothing as late on the line: no evidence of a late running train (it is
// more likely cancelled or held), so it is not placed at the entry.
func TestEntryEstimateUnsupportedOverdueTrainIsNotPlaced(t *testing.T) {
	routes := map[string][]Stop{"E099|d": entryRoute(400, 2400), "E100|d": entryRoute(1000, 3000)}
	trains := []Train{entryTrain("E099|d", 2400, 2460), entryTrain("E100|d", 3000, 0)} // E099 60 s late
	d := entryDay(t, 3400, trains, routes)
	if got, _, ok := d.entryEstimate(3400, "E100|d"); ok {
		t.Fatalf("unsupported overdue train placed at %v", got)
	}
}

// Trains cannot overtake: a not-yet-due train is no earlier at the entry than the train
// scheduled ahead of it plus the minimum headway.
func TestEntryEstimateQueuesBehindTrainAhead(t *testing.T) {
	routes := map[string][]Stop{"E099|d": entryRoute(400, 2400), "E100|d": entryRoute(1000, 3000), "E101|d": entryRoute(1300, 3300)}
	trains := []Train{entryTrain("E099|d", 2400, 3300), entryTrain("E100|d", 3000, 0), entryTrain("E101|d", 3300, 0)}
	d := entryDay(t, 3400, trains, routes)
	ahead, _, _ := d.entryEstimate(3400, "E100|d")
	got, _, ok := d.entryEstimate(3400, "E101|d")
	if h := crossingProfileFor(CrossingOrder[0]).headway[1]; !ok || got < ahead+h {
		t.Fatalf("queued train at %v, ahead at %v: want >= ahead+%v", got, ahead, h)
	}
}

// Routes that start inside the corridor keep the origin estimate.
func TestEntryEstimateCorridorOriginUnchanged(t *testing.T) {
	r := entryRoute(1000, 3000)[1:]
	d := entryDay(t, 2000, []Train{entryTrain("E100|d", 3000, 0)}, map[string][]Stop{"E100|d": r})
	if got, _, ok := d.entryEstimate(2000, "E100|d"); ok {
		t.Fatalf("corridor-origin train placed by the entry estimate at %v", got)
	}
}

// End to end with the embedded history: a southbound DART that has not yet been seen at
// Connolly, 7 minutes before it is due there, must be forecast at Lansdowne near its
// schedule, not restarted at its origin (Malahide) at the issue time and pushed off the
// 30-minute chart.
func TestTrainForecastUnseenTrainNotRestartedAtOrigin(t *testing.T) {
	e, err := NewEngine()
	if err != nil {
		t.Fatal(err)
	}
	d, err := NewDay("2026-12-16", e.history)
	if err != nil {
		t.Fatal(err)
	}
	r, ok := d.Routes["E222"]
	if !ok || len(r.Seq) == 0 || r.Seq[0] == "CNLLY" || r.Schedule["CNLLY"][0] == 0 || r.Schedule["LDWNE"][0] == 0 {
		t.Skip("history route for E222 not available")
	}
	var stops []Stop
	for i, c := range r.Seq {
		if _, onCorridor := ST[c]; onCorridor {
			s := r.Schedule[c]
			stops = append(stops, Stop{Code: c, Order: i + 1, ScheduledA: int64(nonzeroAdd(s[0], d.Zero)), ScheduledD: int64(nonzeroAdd(s[1], d.Zero))})
		}
	}
	id := "E222|16 Dec 2026"
	n := d.Zero + r.Schedule["CNLLY"][0] - 420
	if err := d.Ingest(n, []Train{{ID: id, Code: "E222", Direction: "S", CurrentStatus: "N", Stops: stops}}, nil, 0); err != nil {
		t.Fatal(err)
	}
	fc, src := d.trainForecast(n, id, nil)
	q, ok := fc[Key{Code: "cx", Event: "lansdowne"}]
	due := d.Zero + r.Schedule["LDWNE"][0]
	if !ok || src != "entry" || q[0] > n+1800 || q[0] < due-300 || q[0] > due+300 {
		t.Fatalf("source %q, Lansdowne %v; want entry estimate within 5 min of schedule %v (issue %v)", src, q[0], due, n)
	}
}

func nonzeroAdd(x, zero float64) float64 {
	if x == 0 {
		return 0
	}
	return x + zero
}

// A train recorded at the entry a minute ago still holds the train behind it back by the
// minimum headway: an unseen train cannot be placed right behind it.
func TestEntryEstimateQueuesBehindTrainJustRecorded(t *testing.T) {
	routes := map[string][]Stop{"E099|d": entryRoute(400, 2400), "E100|d": entryRoute(1400, 3400)}
	trains := []Train{entryTrain("E099|d", 2400, 3340), entryTrain("E100|d", 3400, 0)}
	d := entryDay(t, 3350, trains, routes)
	got, _, ok := d.entryEstimate(3350, "E100|d")
	if h := crossingProfileFor(CrossingOrder[0]).headway[1]; !ok || got < 3340+h {
		t.Fatalf("placed at %v, %v s behind a train recorded at the entry at 3340; want >= %v", got, got-3340, 3340+h)
	}
}

// When station boards are reporting trains of the same kind before the corridor today, an
// unseen train that should already have left its origin has most likely not left: it is not
// placed at the entry (the origin estimate is kept).
func TestEntryEstimateNotUsedWhenBoardsReportSuchTrainsOutside(t *testing.T) {
	routes := map[string][]Stop{"E098|d": entryRoute(1500, 3500), "E100|d": entryRoute(1000, 3000)}
	reported := entryTrain("E098|d", 3500, 0)
	reported.Boards = []Board{boardAt(1600, "Departed Malahide")}
	d := &Day{State: NewState(), Routes: map[string]Route{}, names: map[string]string{"Malahide": "MHIDE"}}
	if err := d.Ingest(1700, []Train{reported, entryTrain("E100|d", 3000, 0)}, routes, 0); err != nil {
		t.Fatal(err)
	}
	d.RebuildSameDay()
	if a, ok := d.anchor("E098|d", 1700); !ok || a.Code != "MHIDE" {
		t.Fatalf("fixture: board position outside the corridor not recorded: %v %v", a, ok)
	}
	if got, _, ok := d.entryEstimate(1700, "E100|d"); ok {
		t.Fatalf("unseen train placed at %v although boards report such trains before the corridor", got)
	}
	// Without any board reports (a feed outage before the corridor) it is placed.
	d2 := entryDay(t, 1700, []Train{entryTrain("E100|d", 3000, 0)}, map[string][]Stop{"E100|d": entryRoute(1000, 3000)})
	if _, _, ok := d2.entryEstimate(1700, "E100|d"); !ok {
		t.Fatal("unseen train not placed during a board outage")
	}
}

// A train not yet due to leave its origin keeps the origin estimate (schedule plus its
// history of origin lateness); the entry estimate only replaces the restart at the issue time.
func TestEntryEstimateOnlyOnceOriginDepartureIsDue(t *testing.T) {
	routes := map[string][]Stop{"E100|d": entryRoute(2500, 4500)}
	d := entryDay(t, 2000, []Train{entryTrain("E100|d", 4500, 0)}, routes)
	if got, _, ok := d.entryEstimate(2000, "E100|d"); ok {
		t.Fatalf("train not yet due at its origin placed at the entry at %v", got)
	}
}

// Long-distance (non-DART) services run for hours before the corridor without being
// observed, so "on schedule at the entry" is not a safe assumption: they keep the origin
// estimate.
func TestEntryEstimateOnlyForDARTServices(t *testing.T) {
	routes := map[string][]Stop{"A617|d": entryRoute(1000, 3000)}
	tr := entryTrain("A617|d", 3000, 0)
	d := entryDay(t, 2000, []Train{tr}, routes)
	if got, _, ok := d.entryEstimate(2000, "A617|d"); ok {
		t.Fatalf("long-distance train placed at the entry at %v", got)
	}
}

// Dense queue: 16 unseen DARTs 60 s apart in the timetable. Whatever order they are asked
// for, each is placed at least the minimum headway after the train scheduled ahead of it.
func TestEntryEstimateDenseQueueKeepsTimetableOrder(t *testing.T) {
	const k = 16
	routes := map[string][]Stop{}
	var trains []Train
	ids := make([]string, k)
	for i := 0; i < k; i++ {
		id := "E" + string(rune('P'-i)) + "00|d" // alphabetical order is the reverse of the timetable
		ids[i] = id
		routes[id] = entryRoute(1000+float64(60*i), 3000+float64(60*i))
		trains = append(trains, entryTrain(id, 3000+float64(60*i), 0))
	}
	d := entryDay(t, 2000, trains, routes)
	h := crossingProfileFor(CrossingOrder[0]).headway[1]
	got := make([]float64, k)
	for i := k - 1; i >= 0; i-- { // latest-scheduled first: the deepest chain
		v, _, ok := d.entryEstimate(2000, ids[i])
		if !ok {
			t.Fatalf("%s not placed", ids[i])
		}
		got[i] = v
	}
	for i := 1; i < k; i++ {
		if got[i] < got[i-1]+h-1e-6 {
			t.Fatalf("%s at %v is %v s behind %s at %v; want >= %v", ids[i], got[i], got[i]-got[i-1], ids[i-1], got[i-1], h)
		}
	}
}

// Keep the legacy estimate for a northbound DART missing upstream observations;
// the replacement is validated for southbound corridor entry only.
func TestEntryEstimateDoesNotPlaceUnobservedNorthbound(t *testing.T) {
	r := []Stop{
		{Code: "BRAY", Order: 1, ScheduledD: 1000},
		{Code: "DLERY", Order: 2, ScheduledA: 3000, ScheduledD: 3060},
		{Code: "BROCK", Order: 3, ScheduledA: 3620, ScheduledD: 3660},
	}
	id := "E800|d"
	train := Train{ID: id, Code: "E800", Direction: "N", CurrentStatus: "N", Stops: r[1:]}
	d := entryDay(t, 2000, []Train{train}, map[string][]Stop{id: r})
	if _, ok := d.anchor(id, 2000); ok {
		t.Fatal("fixture unexpectedly has observed movement")
	}
	if got, _, ok := d.entryEstimate(2000, id); ok {
		t.Fatalf("unobserved northbound train was placed at %v", got)
	}
}

// Unrelated feed recovery must not restart a previously placed train at its
// origin, including when its old estimated entry clock has just passed.
func TestEntryClockSurvivesUnrelatedBoardRecovery(t *testing.T) {
	const id = "E100|d"
	const other = "E098|d"
	routes := map[string][]Stop{id: entryRoute(1000, 3000), other: entryRoute(1500, 3500)}
	tr := entryTrain(id, 3000, 0)
	d := entryDay(t, 2900, []Train{tr}, routes)
	if got, _, ok := d.entryEstimate(2900, id); !ok || got != 3000 {
		t.Fatalf("fixture entry = %v, %v", got, ok)
	}
	d.lastEntries = d.entryMemo
	peer := entryTrain(other, 3500, 0)
	peer.Boards = []Board{boardAt(2940, "Departed Malahide")}
	d.names["Malahide"] = "MHIDE"
	for _, now := range []float64{2941, 2999, 3000, 3001, 3300, 6700} {
		if err := d.Ingest(now, []Train{tr, peer}, routes, 0); err != nil {
			t.Fatal(err)
		}
		d.RebuildSameDay()
		if now == 2941 && !d.boardsReportOutside(id, "S", now) {
			t.Fatal("fixture did not simulate outside boards recovering")
		}
		if got, _, ok := d.entryEstimate(now, id); !ok || got != 3000 {
			t.Fatalf("issue %v restarted or lost entry: %v, %v", now, got, ok)
		}
		d.lastEntries = d.entryMemo
	}
	tr = entryTrain(id, 3000, 6701)
	if err := d.Ingest(6702, []Train{tr}, routes, 0); err != nil {
		t.Fatal(err)
	}
	d.RebuildSameDay()
	if d.entryBase(6702, id).placed || d.entryBase(6702, id).t != 6701 {
		t.Fatal("a real entry stamp did not supersede the estimate")
	}
}
