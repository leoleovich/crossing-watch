package native

import "testing"

func TestRouteBoundTargets(t *testing.T) {
	d := &Day{State: NewState(), names: map[string]string{
		"North terminal": "CNLLY", "South terminal": "BTSTN", "Adjacent station": "LDWNE",
	}}
	targets := []Key{{Code: "cx", Event: "lansdowne"}, {Code: "cx", Event: "serpentine"}, {Code: "cx", Event: "merrion"}, {Code: "CNLLY", Event: "A"}}
	for _, tc := range []struct {
		name, dir, origin, dest string
		count                   int
	}{
		{"north of corridor", "N", "North terminal", "Unknown", 1},
		{"south of corridor", "S", "South terminal", "Unknown", 1},
		{"terminates before corridor", "S", "Unknown", "North terminal", 1},
		{"through corridor", "S", "North terminal", "South terminal", 4},
		{"adjacent platform", "S", "Adjacent station", "South terminal", 4},
		{"contradictory current metadata", "N", "North terminal", "South terminal", 4},
		{"unknown endpoints", "N", "Unknown", "Unknown", 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d.State.Meta["service"] = TrainMeta{Direction: tc.dir, Origin: tc.origin, Destination: tc.dest}
			if got := d.routeBoundTargets(1000, "service", targets); len(got) != tc.count {
				t.Fatalf("got %v want %d targets", got, tc.count)
			}
		})
	}
}

func TestRouteBoundTargetsRespectsActualMovement(t *testing.T) {
	d := &Day{State: NewState(), names: map[string]string{"North terminal": "CNLLY"}}
	d.State.Meta["service"] = TrainMeta{Direction: "N", Origin: "North terminal"}
	d.State.Stamps["service"] = map[Key][]Stamp{{Code: "SMONT", Event: "A"}: {{At: 1000, Time: 950}}}
	targets := []Key{{Code: "cx", Event: "lansdowne"}}
	if got := d.routeBoundTargets(999, "service", targets); len(got) != 0 {
		t.Fatalf("future movement changed forecast: %v", got)
	}
	if got := d.routeBoundTargets(1000, "service", targets); len(got) != 1 {
		t.Fatalf("known conflicting movement must override metadata: %v", got)
	}
}
