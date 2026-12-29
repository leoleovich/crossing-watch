package native

import (
	"reflect"
	"testing"
	"time"
)

func TestDatedLiveRoutesDoNotReplaceEachOtherOrTemplate(t *testing.T) {
	zero := float64(time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC).Unix())
	previous, today := "E000|11 Dec 2026", "E000|12 Dec 2026"
	d := &Day{State: NewState(), Zero: zero, Routes: map[string]Route{"E000": {Seq: []string{"CNLLY", "GCDK"}, Schedule: map[string][2]float64{"CNLLY": {100, 120}, "GCDK": {400, 420}}}}}
	input := []Train{{ID: previous, Code: "E000", Direction: "S"}, {ID: today, Code: "E000", Direction: "N"}}
	routes := map[string][]Stop{previous: {{Code: "GCDK", Order: 1, ScheduledD: int64(zero) + 10}, {Code: "LDWNE", Order: 2, ScheduledA: int64(zero) + 100}}, today: {{Code: "SMONT", Order: 1, ScheduledD: int64(zero) + 400}, {Code: "LDWNE", Order: 2, ScheduledA: int64(zero) + 550}}}
	if err := d.Ingest(zero+20, input, routes, 0); err != nil {
		t.Fatal(err)
	}
	if got := d.seqOf(previous); !reflect.DeepEqual(got, []string{"GCDK", "LDWNE"}) {
		t.Fatalf("prior service route overwritten: %v", got)
	}
	if got := d.seqOf(today); !reflect.DeepEqual(got, []string{"SMONT", "LDWNE"}) {
		t.Fatalf("current service route overwritten: %v", got)
	}
	if got := d.seqOf("E000|13 Dec 2026"); !reflect.DeepEqual(got, []string{"CNLLY", "GCDK"}) {
		t.Fatalf("historical template overwritten: %v", got)
	}
	if got := d.sched(previous, "LDWNE"); got != [2]float64{zero + 100, 0} {
		t.Fatalf("old live schedule double shifted: %v", got)
	}
	if got := d.sched(today, "LDWNE"); got != [2]float64{zero + 550, 0} {
		t.Fatalf("new live schedule overwritten: %v", got)
	}
	if got := d.schedStep(previous, d.seqOf(previous), 1, 2); got != 90 {
		t.Fatalf("prior running time became another service's: %v", got)
	}
}

func TestHistoricalScheduleUsesDatedServiceMidnight(t *testing.T) {
	zero := float64(time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC).Unix())
	d := &Day{State: NewState(), Zero: zero, Routes: map[string]Route{"E000": {Seq: []string{"GCDK", "LDWNE"}, Schedule: map[string][2]float64{"GCDK": {86300, 86330}, "LDWNE": {86490, 86510}}}}}
	prior, today, future := "E000|11 Dec 2026", "E000|12 Dec 2026", "E000|13 Dec 2026"
	for id, want := range map[string]float64{prior: zero + 90, today: zero + 86490, future: zero + 2*86400 + 90} {
		got := d.sched(id, "LDWNE")
		if got[0] != want {
			t.Fatalf("%s: %v want %v", id, got, want)
		}
	}
	d.State.Schedule[prior] = map[string][2]float64{"LDWNE": {zero + 125, zero + 145}}
	if got := d.sched(prior, "LDWNE"); got != [2]float64{zero + 125, zero + 145} {
		t.Fatalf("observed exact schedule lost: %v", got)
	}
	if got := d.sched("E000|fixture", "LDWNE"); got[0] != zero+86490 {
		t.Fatalf("invalid date changed legacy fixture: %v", got)
	}
}
