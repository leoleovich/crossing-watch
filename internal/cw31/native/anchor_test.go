package native

import "testing"

// The anchor is the furthest event along the train's own route that is already visible. An event at a
// station off that route is ignored whatever order the map is walked in, and a further event that is not
// yet visible at the issue does not count.
func TestAnchorIgnoresOffRouteAndNotYetVisibleEvents(t *testing.T) {
	id := "E999|08 Dec 2026"
	d := &Day{Routes: map[string]Route{"E999": {Seq: []string{"HOWTH", "CNLLY", "TARA", "PERSE", "GCDK"}}}}
	d.same = &sameDay{ev: map[string]map[Key][]Stamp{id: {
		{"BRAY", "A"}:  {{At: 100, Time: 95}},
		{"CNLLY", "D"}: {{At: 200, Time: 190}},
		{"TARA", "A"}:  {{At: 300, Time: 290}},
		{"PERSE", "A"}: {{At: 900, Time: 890}},
	}}}
	for i := 0; i < 20; i++ {
		if a, ok := d.anchor(id, 400); !ok || a != (Anchor{"TARA", "A", 290}) {
			t.Fatalf("anchor %v %v, want the visible Tara Street arrival at 290", a, ok)
		}
	}
}
