package native

import (
	"reflect"
	"testing"
)

func TestCarriedMovementCannotMatureAfterDisappearance(t *testing.T) {
	d, a, b, n := dropoutFixture(t)
	a.Stops = []Stop{
		{Code: "PERSE", Departure: n - 30, ScheduledD: n - 60},
		{Code: "GCDK", Arrival: n + 5, Departure: n + 75, ScheduledA: n + 30, ScheduledD: n + 60},
	}
	original := append([]Stop(nil), a.Stops...)
	out := Result{Windows: map[string][]Window{"serpentine": {{Start: n + 60, End: n + 420, Members: []Member{{ID: a.ID, ETA: n + 390}}}}}}
	d.observe(n, 0, []Train{a, b}, out, map[string]map[Key]float64{a.ID: {{Code: "PERSE", Event: "D"}: float64(n - 30)}})
	if got := d.tracks[a.ID].train.Stops[1].Departure; got != 0 {
		t.Fatalf("future movement was saved into carry: %d", got)
	}
	// Also model a checkpoint saved before the guard existed.
	legacy := d.tracks[a.ID]
	legacy.train = a
	d.tracks[a.ID] = legacy
	rows, kept := d.restore(Request{Epoch: n + 90, Available: true, Trains: []Train{b}})
	if len(kept) != 1 || len(rows) != 2 {
		t.Fatal("fixture loses isolated train")
	}
	want := append([]Stop(nil), original...)
	want[1].Departure = 0
	if !reflect.DeepEqual(rows[1].Stops, want) || !reflect.DeepEqual(a.Stops, original) {
		t.Fatalf("future movement matured in carried row: %+v", rows[1].Stops)
	}
	day := &Day{State: NewState(), Routes: map[string]Route{}}
	if err := day.Ingest(float64(n+90), rows, nil, 0); err != nil {
		t.Fatal(err)
	}
	if len(day.State.Stamps[a.ID][Key{Code: "GCDK", Event: "D"}]) != 0 {
		t.Fatal("invented movement became observed while row was missing")
	}
	if got := day.State.Stamps[a.ID][Key{Code: "PERSE", Event: "D"}]; len(got) != 1 || got[0].Time != float64(n-30) {
		t.Fatalf("real movement lost: %+v", got)
	}
}
