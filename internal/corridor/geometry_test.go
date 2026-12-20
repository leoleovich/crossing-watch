package corridor

import "testing"

func TestGeometryCopiesPreserveCrossingOrder(t *testing.T) {
	first := Crossings()
	if len(first) != 5 || first[0].ID != "lansdowne" || first[len(first)-1].ID != "merrion" {
		t.Fatalf("unexpected crossings: %+v", first)
	}
	for i := 1; i < len(first); i++ {
		if first[i].Km <= first[i-1].Km {
			t.Fatalf("out of order crossing: %+v", first[i])
		}
	}
	first[0].ID = "test"
	positions := Stations()
	positions["PERSE"] = 99
	if Crossings()[0].ID != "lansdowne" || Stations()["PERSE"] != 0 {
		t.Fatal("caller changed shared corridor geometry")
	}
}

func TestTravelOrderAndStrictBracketing(t *testing.T) {
	n, s := TravelOrder("N"), TravelOrder("S")
	if len(n) != 5 || len(s) != 5 || len(TravelOrder("unknown")) != 0 {
		t.Fatal("wrong route length")
	}
	for i := range s {
		if s[i] != n[len(n)-1-i] {
			t.Fatalf("travel orders are not reverses: %v / %v", n, s)
		}
	}
	n[0] = "changed"
	d := CrossingDistances()
	km := d["serpentine"]
	d["serpentine"] = -100
	if TravelOrder("N")[0] != "merrion" || CrossingDistances()["serpentine"] != km {
		t.Fatal("mutable corridor geometry escaped")
	}
	if a, b, ok := Bracket("N", km, []string{"missing", "SMONT", "LDWNE", "CNLLY"}); !ok || a != "SMONT" || b != "LDWNE" {
		t.Fatalf("northbound bracket: %s %s %t", a, b, ok)
	}
	if a, b, ok := Bracket("S", km, []string{"SMONT", "LDWNE", "CNLLY"}); !ok || a != "LDWNE" || b != "SMONT" {
		t.Fatalf("southbound bracket: %s %s %t", a, b, ok)
	}
	if _, _, ok := Bracket("S", Stations()["LDWNE"], []string{"GCDK", "LDWNE", "SMONT"}); ok {
		t.Fatal("accepted a non-strict bracket")
	}
	if delta := MinimumTravelSeconds("lansdowne", "serpentine"); delta < 19.75 || delta > 19.77 || delta != MinimumTravelSeconds("serpentine", "lansdowne") {
		t.Fatalf("incorrect travel bound %v", delta)
	}
}
