package native

import (
	"reflect"
	"testing"
	"time"
)

func TestResumePreservesEveryForecastPrior(t *testing.T) {
	// All values below are fabricated. No observation or captured poll data.
	epoch := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC).Unix()
	n := float64(epoch)
	e, err := NewEngine()
	if err != nil {
		t.Fatal(err)
	}
	d, err := NewDay("2026-12-14", e.history)
	if err != nil {
		t.Fatal(err)
	}
	e.date, e.day = "2026-12-14", d
	id := "E000|synthetic"
	opposite := "E001|synthetic"
	key := Key{Code: "SMONT", Event: "D"}
	d.State.Boards = []BoardIssue{{At: n, IDs: []string{id}, Rows: map[string]boardEvidence{id: {Latest: n, LatestLocation: BoardObservation{SourceTime: n, LastLocation: "Departed Sandymount"}}}}}
	d.State.Meta[id] = TrainMeta{Code: "E000", Direction: "S", Kind: "DART"}
	d.State.Stamps[id] = map[Key][]Stamp{key: {{At: n, Time: n - 30}}}
	d.Routes["E000"] = Route{Seq: []string{"SMONT", "SIDNY"}, Schedule: map[string][2]float64{"SMONT": {43200, 43230}, "SIDNY": {43300, 43330}}}
	d.lastEntries = map[string]entryEst{id: {t: n + 1, entry: "SMONT", ok: true, sched: n + 2, placed: true, lazy: true, route: "S", carried: true}}
	d.previousOrigin = map[string]originForecast{id: {at: n, departure: n + 50, route: "S"}}
	d.nearExitPrior = map[string]nearExitEstimate{id: {station: "SMONT", issue: n, arrival: n - 30, departure: n + 20}}
	d.nearExitCorrections = map[nearExitBoardKey]float64{{id: id, station: "SMONT", source: n}: n - 20}
	e.dropout = dropoutState{tracks: map[string]dropoutTrack{id: {train: Train{ID: id, Direction: "S"}, seen: epoch, passes: map[string]int64{"sydney": epoch + 20}}}, cancelled: map[string]int64{opposite: epoch}}
	e.closingPrior = map[string]closingHistory{"sydney": {at: epoch, windows: map[string]lastClosing{id: {start: epoch - 10, end: epoch + 100, passage: epoch + 70}}}}
	e.groupingPrior = groupingHistory{
		issue: n, windows: map[string][]GateWindow{"sydney": {{Start: n + 60, End: n + 150, IDs: []string{id, opposite}}}},
		estimates: map[string]map[Key]Estimate{id: {key: {n + 20, n + 10, n + 30}}},
		holds:     gateTimes{"sydney": {id: n + 70}},
		evidence:  map[string]map[Key]float64{id: {key: n - 30}},
		trains:    map[string]groupingTrainEvidence{id: {state: "running", location: "Sandymount", lat: 53.3, lon: -6.2, detail: epoch}},
	}
	pair := gateJoinPair{first: id, opposite: opposite}
	e.narrowPrior = narrowHistory{issue: n, decision: map[string]map[gateJoinPair]narrowDecision{"sydney": {pair: narrowJoin}}, joined: map[string]map[gateJoinPair]bool{"sydney": {pair: true}}}
	payload, err := e.MarshalResume(epoch)
	if err != nil || len(payload) == 0 {
		t.Fatalf("marshal %d bytes: %v", len(payload), err)
	}
	restored, err := NewEngine()
	if err != nil {
		t.Fatal(err)
	}
	if err = restored.RestoreResume(payload, epoch+45, 0); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(e.resumePriors(), restored.resumePriors()) {
		t.Fatal("some forecast priors were lost")
	}
	if !reflect.DeepEqual(e.day.State, restored.day.State) || !reflect.DeepEqual(e.day.Routes, restored.day.Routes) {
		t.Fatal("operator evidence or route lost")
	}
	if !reflect.DeepEqual(e.dropout.cancelled, restored.dropout.cancelled) {
		t.Fatal("cancellation state lost")
	}
	if _, err = e.MarshalResume(epoch + 1); err == nil {
		t.Fatal("mismatched issue time accepted")
	}
	if err = restored.RestoreResume(payload, epoch+301, 0); err == nil {
		t.Fatal("expired state accepted")
	}
	changed, err := NewEngine()
	if err != nil {
		t.Fatal(err)
	}
	if err = changed.RestoreObservedResume(payload, epoch+45, 0); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(e.day.State, changed.day.State) || !reflect.DeepEqual(e.dropout.cancelled, changed.dropout.cancelled) {
		t.Fatal("source evidence was lost")
	}
	if len(changed.dropout.tracks) != 0 || len(changed.closingPrior) != 0 || changed.groupingPrior.issue != 0 || changed.narrowPrior.issue != 0 || len(changed.day.nearExitPrior) != 0 || len(changed.day.lastEntries) != 0 || len(changed.day.nearExitCorrections) != 0 || len(changed.day.previousOrigin) != 0 {
		t.Fatal("previous build's predictions survived source-only restoration")
	}
	if _, ok := changed.day.Routes["E000"]; ok {
		t.Fatal("old build's synthetic route override survived")
	}

}
