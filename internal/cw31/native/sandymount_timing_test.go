package native

import (
	"reflect"
	"testing"
)

func TestSandymountDepartureStartPreservesClosureMembership(t *testing.T) {
	id := "E-experiment"
	in := GateInput{Issue: 800, Directions: map[string]string{id: "N"}, Forecasts: map[string]map[Key]Estimate{
		id: {{"SIDNY", "D"}: {900}, {"cx", "sandymount"}: {1000}},
	}}
	inputs := []struct {
		name        string
		start       float64
		ids         []string
		unsupported bool
		direction   string
		want        float64
	}{
		{"bounded north", 855, []string{id}, false, "N", 880},
		{"never early close before minimum", 960, []string{id}, false, "N", 935},
		{"south unchanged", 855, []string{id}, false, "S", 855},
		{"pair unchanged", 855, []string{id, "opposing"}, false, "N", 855},
		{"unavailable unchanged", 855, []string{id}, true, "N", 855},
	}
	for _, x := range inputs {
		in.Directions[id] = x.direction
		ns := []GateWindow{{Start: x.start, End: 1025, IDs: x.ids, Unsupported: x.unsupported}}
		trySandymountDepartureStart(in, ns)
		if ns[0].Start != x.want || ns[0].End != 1025 || ns[0].Unsupported != x.unsupported || !reflect.DeepEqual(ns[0].IDs, x.ids) {
			t.Fatalf("%s: %+v", x.name, ns[0])
		}
	}
}
