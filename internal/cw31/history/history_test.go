package history

import "testing"

func TestLoadHistorySeed(t *testing.T) {
	h, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if !sortStrings(h.Dates) || len(h.Names) < 20 {
		t.Fatalf("unexpected history metadata: %d dates, %d locations", len(h.Dates), len(h.Names))
	}
	seen := 0
	for _, d := range h.Dates {
		day, err := h.Day(d)
		if err != nil {
			t.Fatal(err)
		}
		seen += len(day)
	}
	if seen < 1000 {
		t.Fatalf("too little history: %d trains", seen)
	}
}

func sortStrings(in []string) bool {
	if len(in) < 10 {
		return false
	}
	for i := 1; i < len(in); i++ {
		if in[i-1] >= in[i] {
			return false
		}
	}
	return true
}

func TestLoadParametersReturnsIndependentData(t *testing.T) {
	a, err := LoadParameters()
	if err != nil {
		t.Fatal(err)
	}
	if a.Theta <= 0 || a.Theta >= 1 || len(a.GateParams) == 0 {
		t.Fatal("incomplete parameters")
	}
	a.GateParams["synthetic-test-only"] = map[string]float64{"test": 1}
	b, err := LoadParameters()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := b.GateParams["synthetic-test-only"]; ok {
		t.Fatal("loaded parameters share mutable state")
	}
}
