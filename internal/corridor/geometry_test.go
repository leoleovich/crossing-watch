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
