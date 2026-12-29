package native

import (
	"bytes"
	"encoding/gob"
	"testing"
	"time"
)

func TestReversedDepartureQuarantineDoesNotReintroduceBoardAnchor(t *testing.T) {
	const n int64 = 1800000000
	const id = "E901|fixture"
	d := &Day{State: NewState(), Routes: map[string]Route{"E901": {Seq: []string{"TARA", "CNLLY", "GCDK"}}}, names: map[string]string{"Dublin Connolly": "CNLLY", "Tara Street": "TARA"}}
	bad := n - 1000
	clock := func(v int64) string { return time.Unix(v, 0).UTC().Format(time.RFC3339) }
	first := Train{ID: id, Code: "E901", Direction: "S", Stops: []Stop{{Code: "CNLLY", Kind: "S", Order: 2, Departure: bad}}, Boards: []Board{{Station: "CNLLY", Seen: n - 100, SourceTime: clock(n - 100), LastLocation: "Arrived Tara Street"}}}
	if err := d.Ingest(float64(n-100), []Train{first}, nil, 0); err != nil {
		t.Fatal(err)
	}
	first.CurrentStatus, first.LastLocation = "R", "CNLLY"
	first.ReportedLat, first.ReportedLon = 53.3531, -6.2459
	first.LastCurrent, first.LastDetail, first.LastEvent = n, n, n-60
	first.Stops = []Stop{{Code: "TARA", Kind: "S", Order: 1, Arrival: n - 240, Departure: n - 180}, {Code: "CNLLY", Kind: "S", Order: 2, Arrival: n - 60, Departure: bad}, {Code: "GCDK", Kind: "S", Order: 3}}
	first.Boards = []Board{{Station: "CNLLY", Seen: n, SourceTime: clock(n), LastLocation: "Arrived Dublin Connolly"}}
	if err := d.Ingest(float64(n), []Train{first}, nil, 0); err != nil {
		t.Fatal(err)
	}
	// Even a stale premature departure board published after the arrival
	// but before the corroborating Arrived update must be ignored.
	d.State.Boards = append(d.State.Boards[:1], append([]BoardIssue{{At: float64(n - 30), IDs: []string{id}, Rows: map[string]boardEvidence{id: {LatestLocation: BoardObservation{SourceTime: float64(n - 30), LastLocation: "Departed Dublin Connolly"}}}}}, d.State.Boards[1:]...)...)
	d.RebuildSameDay()
	if got, ok := d.anchor(id, float64(n)); !ok || got != (Anchor{Code: "CNLLY", Event: "A", Time: float64(n - 60)}) {
		t.Fatalf("bad or inferred departure still anchors route: %+v", got)
	}
	if first.Stops[1].Departure != bad {
		t.Fatal("raw movement modified")
	}
	var buf bytes.Buffer
	if err := gob.NewEncoder(&buf).Encode(d.State); err != nil {
		t.Fatal(err)
	}
	var restored State
	if err := gob.NewDecoder(&buf).Decode(&restored); err != nil {
		t.Fatal(err)
	}
	d.State = &restored
	d.RebuildSameDay()
	if got, _ := d.anchor(id, float64(n)); got.Event != "A" {
		t.Fatal("premature board anchor returned after restart")
	}
	first.LastCurrent = 0
	if err := d.Ingest(float64(n+60), []Train{first}, nil, 0); err != nil {
		t.Fatal(err)
	}
	if len(d.State.Stamps[id][Key{Code: "CNLLY", Event: "D"}]) != 0 {
		t.Fatal("old carried value returned")
	}
	first.Stops[1].Departure = n + 70
	if err := d.Ingest(float64(n+75), []Train{first}, nil, 0); err != nil {
		t.Fatal(err)
	}
	d.RebuildSameDay()
	if got, ok := d.anchor(id, float64(n+75)); !ok || got.Event != "D" || got.Time != float64(n+70) {
		t.Fatalf("revised departure not accepted: %+v", got)
	}
}
func TestReversedDepartureRequiresConcordantEvidence(t *testing.T) {
	const n int64 = 1800000000
	d := &Day{State: NewState()}
	row := Train{ID: "E901|fixture", Stops: []Stop{{Code: "TARA", Kind: "S", Order: 1, Arrival: n - 240, Departure: n - 180}, {Code: "CNLLY", Kind: "S", Order: 2, Arrival: n - 60, Departure: n - 1000}, {Code: "GCDK", Kind: "S", Order: 3}}}
	matched := map[string]Board{"CNLLY": {Station: "CNLLY", SourceTime: time.Unix(n, 0).UTC().Format(time.RFC3339), LastLocation: "Arrived Dublin Connolly"}}
	if !d.reversedDepartureCorroborated(row, row.Stops[1], matched, 0) {
		t.Fatal("fixture not eligible")
	}
	m := matched["CNLLY"]
	m.LastLocation = "Departed Dublin Connolly"
	matched["CNLLY"] = m
	if d.reversedDepartureCorroborated(row, row.Stops[1], matched, 0) {
		t.Fatal("departure corroborated by board cannot be removed")
	}
	m.LastLocation = "Arrived Dublin Connolly"
	matched["CNLLY"] = m
	row.Stops[2].Arrival = n - 30
	if d.reversedDepartureCorroborated(row, row.Stops[1], matched, 0) {
		t.Fatal("downstream observed movement cannot be removed")
	}
}
