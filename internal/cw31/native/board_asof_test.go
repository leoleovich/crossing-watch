package native

import (
	"reflect"
	"testing"
)

func TestFutureBoardFilterUsesDublinWallClockAndCopies(t *testing.T) {
	const epoch, offset = int64(1800000000), 3600
	issue := epoch + offset
	// A backdated Seen field can mean a board row was removed, not that
	// the source event is imaginary. Preserve these older rows.
	aged := boardAt(issue-30, "Departed Park")
	aged.Seen = epoch - 151
	future := boardAt(issue+1, "Departed Road")
	future.Seen = epoch
	lateReceipt := boardAt(issue-1, "Departed Road")
	lateReceipt.Seen = epoch + 1
	valid := boardAt(issue, "Arrived Road")
	valid.Seen = epoch
	original := []Board{aged, future, lateReceipt, valid}
	req := Request{Epoch: epoch, UTCOffset: offset, Trains: []Train{{ID: "a", Boards: original}, {ID: "b", Boards: []Board{future}}, {ID: "c", Boards: []Board{valid}}}}
	got := withoutFutureBoardEvidence(req)
	if !reflect.DeepEqual(got.Trains[0].Boards, []Board{aged, valid}) || len(got.Trains[1].Boards) != 0 || !reflect.DeepEqual(got.Trains[2], req.Trains[2]) {
		t.Fatalf("valid / future clocks not separated: %+v", got.Trains)
	}
	if !reflect.DeepEqual(req.Trains[0].Boards, []Board{aged, future, lateReceipt, valid}) || len(req.Trains[1].Boards) != 1 {
		t.Fatal("mutated caller-owned data")
	}
}

func TestHistoricalImpossibleSourceCannotAdvanceAnchorAfterResume(t *testing.T) {
	const id = "E000|fixture"
	d := &Day{State: NewState(), Routes: map[string]Route{id: {Seq: []string{"SMONT", "LDWNE", "GCDK"}}}, names: map[string]string{"Park": "SMONT", "Road": "LDWNE", "Dock": "GCDK"}}
	d.State.Meta[id] = TrainMeta{Code: "E000", Direction: "N", Kind: "DART"}
	d.State.Boards = []BoardIssue{
		{At: 1000, IDs: []string{id}, Rows: map[string]boardEvidence{id: {Latest: 990, LatestLocation: BoardObservation{990, "Departed Park"}}}},
		// This is an older cache created before issue-aware board admission.
		{At: 1050, IDs: []string{id}, Rows: map[string]boardEvidence{id: {Latest: 1170, LatestLocation: BoardObservation{1170, "Departed Dock"}}}},
	}
	d.RebuildSameDay()
	if got, ok := d.anchor(id, 1200); !ok || got.Code != "SMONT" || got.Time != 958 {
		t.Fatalf("future report matured into anchor: %+v %v", got, ok)
	}
}
