package native

import "testing"

func TestStationCoordinateTransitionClockIsCausal(t *testing.T) {
	t0 := Train{ID: "E123|fixture", Code: "E123", Direction: "N", CurrentStatus: "R", ReportedLat: 53.3206, ReportedLon: -6.2111}
	a, ok := trackBoardCoordinate(t0, 850, 860, boardCoordinateTrack{})
	if !ok || a.First != 0 {
		t.Fatalf("first observation is not a transition: %+v", a)
	}
	t0.ReportedLat, t0.ReportedLon = 53.3281, -6.22116
	b, ok := trackBoardCoordinate(t0, 900, 910, a)
	if !ok || b.First != 900 || b.Before != 850 {
		t.Fatalf("forward transition not retained: %+v", b)
	}
	c, ok := trackBoardCoordinate(t0, 950, 960, b)
	if !ok || c.First != 900 || c.Before != 850 {
		t.Fatalf("station repetition rewrote transition: %+v", c)
	}
	if _, ok := trackBoardCoordinate(t0, 960, 959, c); ok {
		t.Fatal("future coordinate accepted")
	}
	a, ok = trackBoardCoordinate(t0, 1100, 1110, c)
	if !ok || a.First != 0 {
		t.Fatal("gap carried unsupported transition")
	}
	t0.ReportedLat, t0.ReportedLon = 53.3206, -6.2111
	a, ok = trackBoardCoordinate(t0, 980, 990, c)
	if !ok || a.First != 0 {
		t.Fatal("backward station accepted as forward transition")
	}
}
func TestCoordinateDepartureUsesOnlyIssueVisibleEvidence(t *testing.T) {
	const id = "E123|fixture"
	d := &Day{State: NewState()}
	d.State.Meta[id] = TrainMeta{Code: "E123", Direction: "N", Kind: "DART"}
	key := Key{Code: "SMONT", Event: "D"}
	seq := []string{"SIDNY", "SMONT", "LDWNE", "GCDK"}
	e := boardEvidence{PositionFirst: 900, PositionBefore: 850, PositionDirection: "N"}
	known := map[Key][]Stamp{{Code: "SMONT", Event: "A"}: {{At: 950, Time: 930}, {At: 1001, Time: 952}}}
	got, ok := d.coordinateDepartureTime(id, key, 1000, 985, 940, e, 953, seq, known)
	if !ok || got != 950 {
		t.Fatalf("want 950 from causal midpoint, got %v %v", got, ok)
	}
	known[Key{Code: "SMONT", Event: "A"}] = []Stamp{{At: 999, Time: 952}}
	if _, ok = d.coordinateDepartureTime(id, key, 1000, 985, 940, e, 953, seq, known); ok {
		t.Fatal("inferred departure before already received arrival")
	}
	if _, ok = d.coordinateDepartureTime(id, key, 1000, 985, 940, e, 954, seq, nil); ok {
		t.Fatal("changed independent clock")
	}
	if _, ok = d.coordinateDepartureTime(id, key, 1000, 985, 800, e, 953, seq, nil); ok {
		t.Fatal("stale board transition")
	}
	d.State.Meta[id] = TrainMeta{Code: "E123", Direction: "S", Kind: "DART"}
	e = boardEvidence{PositionFirst: 950, PositionBefore: 900, PositionDirection: "S"}
	got, ok = d.coordinateDepartureTime(id, Key{Code: "GCDK", Event: "D"}, 1010, 1000, 955, e, 968, []string{"PERSE", "GCDK", "LDWNE"}, nil)
	if !ok || got != 974 {
		t.Fatalf("want 974 from occupation-binned residual, got %v %v", got, ok)
	}
	if _, ok = d.coordinateDepartureTime(id, Key{Code: "SMONT", Event: "D"}, 1010, 1000, 955, e, 968, []string{"LDWNE", "SMONT", "SIDNY"}, nil); ok {
		t.Fatal("changed near-platform departure policy")
	}
}

func TestCoordinateCorrectionLeavesSameDayMovementEvidenceUntouched(t *testing.T) {
	const id = "E123|fixture"
	k := Key{Code: "SMONT", Event: "D"}
	d := &Day{State: NewState(), Routes: map[string]Route{"E123": {Seq: []string{"SIDNY", "SMONT", "LDWNE"}}}}
	d.State.Meta[id] = TrainMeta{Code: "E123", Direction: "N", Kind: "DART"}
	d.same = &sameDay{ev: map[string]map[Key][]Stamp{id: {k: {{At: 1000, Time: 953}, {At: 1060, Time: 960}}}}, positionAnchor: map[coordinateAnchorKey]float64{{id, k, 1000}: 950}}
	d.coordinateAnchorEnabled = map[string]bool{id: true}
	a, ok := d.anchor(id, 1000)
	if !ok || a.Time != 950 {
		t.Fatalf("own anchor not corrected: %+v", a)
	}
	if d.same.ev[id][k][0].Time != 953 {
		t.Fatal("synthetic correction rewrote same-day evidence")
	}
	a, ok = d.anchor(id, 1060)
	if !ok || a.Time != 960 {
		t.Fatalf("later actual stamp not preserved: %+v", a)
	}
}
