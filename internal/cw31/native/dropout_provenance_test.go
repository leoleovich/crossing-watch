package native

import (
	"context"
	"testing"
)

func TestDropoutNeedsDepartureEvidenceAfterNewerNotRunningReport(t *testing.T) {
	d, train, peer, epoch := dropoutFixture(t)
	train.Boards = nil
	train.CurrentStatus = "N"
	train.LastCurrent = epoch - 3
	out := Result{Windows: map[string][]Window{
		"lansdowne": {{Start: epoch + 340, End: epoch + 480, Members: []Member{{ID: train.ID, ETA: epoch + 450}}}},
	}}
	move := map[string]map[Key]float64{train.ID: {{Code: "CNLLY", Event: "A"}: float64(epoch - 16)}}
	d.observe(epoch, 0, []Train{train, peer}, out, move)
	got, kept := d.restore(Request{Epoch: epoch + 300, Available: true, Trains: []Train{peer}})
	if len(got) != 1 || got[0].ID != peer.ID || len(kept) != 0 {
		t.Fatal("terminal arrival and a newer not-running status must not authorize stale continuation")
	}
	move[train.ID][Key{Code: "CNLLY", Event: "D"}] = float64(epoch - 1)
	d.observe(epoch, 0, []Train{train, peer}, out, move)
	got, kept = d.restore(Request{Epoch: epoch + 300, Available: true, Trains: []Train{peer}})
	if len(got) != 2 || kept[train.ID]["lansdowne"] != epoch+450 {
		t.Fatal("a real departure newer than the not-running status should authorize bounded continuation")
	}
}

func TestDropoutEngineDoesNotManufactureFeedFromLastCachedTrain(t *testing.T) {
	d, train, _, epoch := dropoutFixture(t)
	engine := Engine{date: "1970-01-01", dropout: d}
	out, err := engine.Predict(context.Background(), Request{Epoch: epoch + 300, Available: true})
	if err != nil {
		t.Fatal(err)
	}
	if out.Available || len(out.Windows) != 0 || len(out.CarriedDirections) != 0 {
		t.Fatal("losing the final real input row is an outage, not an isolated train dropout")
	}
	if _, stillCached := engine.dropout.tracks[train.ID]; !stillCached {
		t.Fatal("whole-feed outage should not refresh or prematurely discard an otherwise unexpired track")
	}
}
