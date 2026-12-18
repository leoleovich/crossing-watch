package native

import "testing"

func TestReviewR2RequiresSourceNotAfterReceipt(t *testing.T) {
	f := newPositionLossFixture(t)
	row := f.currentRow()
	row.Seen = int64(f.n - 35)
	row.SourceTime = boardClock(f.n - 5)
	d := f.day(t, f.poll([]Board{row}, false, false))
	if _, src := d.trainForecast(f.n, positionLossTarget, nil); src == "board" {
		t.Fatal("row accepted even though its source timestamp is 30 seconds after receipt")
	}
}

func TestReviewR2DoesNotTreatMissingRunningStatusAsRunning(t *testing.T) {
	f := newPositionLossFixture(t)
	for _, status := range []string{"", "T"} {
		for _, withBoard := range []bool{false, true} {
			tr := f.poll(nil, false, false)
			tr[0].CurrentStatus = status
			if withBoard {
				tr[0].Boards = []Board{f.currentRow()}
			}
			d := f.day(t, tr)
			if _, src := d.trainForecast(f.n, positionLossTarget, nil); src != "abstain" {
				t.Errorf("status %q, board %t, got %q instead of existing absence handling", status, withBoard, src)
			}
		}
	}
}
