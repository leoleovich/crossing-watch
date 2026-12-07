package main

import "testing"

func TestPassThroughNeedsFreshExplicitServiceEvidence(t *testing.T) {
	q := NewTracker()
	n := int64(10000)
	x := tr(q, "X", "S", n,
		Stop{Code: "GCDK", Order: 1, Kind: "S", ExpectedA: n + 30, ExpectedD: n + 60},
		Stop{Code: "LDWNE", Order: 2, Kind: "T", ExpectedA: n + 135, ExpectedD: n + 135},
		Stop{Code: "SMONT", Order: 3, Kind: "T", ExpectedA: n + 205, ExpectedD: n + 205},
		Stop{Code: "SIDNY", Order: 4, Kind: "S", ExpectedA: n + 350, ExpectedD: n + 380})
	x.Kind = "Train"
	ps, _ := q.predictions(n)
	for _, id := range []string{"lansdowne", "serpentine", "sandymount"} {
		got := ps[id]
		if len(got) != 1 || !got[0].PassThrough {
			t.Fatalf("%s: %v", id, got)
		}
	}
	if got := ps["sydney"]; len(got) != 1 || got[0].PassThrough {
		t.Fatalf("stopping Sydney service: %v", got)
	}
	c := Crossing{ID: "serpentine"}
	x.Board["LDWNE"] = Row{Location: "S", A: n + 135, D: n + 170}
	x.BoardSeen["LDWNE"] = n
	if passThroughAtCrossing(x, c, n) {
		t.Fatal("fresh passenger stop contradicts timing point")
	}
	delete(x.Board, "LDWNE")
	if passThroughAtCrossing(x, c, n+detailFresh+1) {
		t.Fatal("stale detail cannot prove a current pass-through")
	}
	q.ingestDetail(x, []Stop{{Code: "LDWNE", Order: 2, Kind: "T", ExpectedA: n + 135, ExpectedD: n + 135}}, n+1)
	x.Kind = "InterCity"
	if passThroughAtCrossing(x, c, n+1) {
		t.Fatal("one current timing point and an InterCity label do not prove both station skips")
	}
}
