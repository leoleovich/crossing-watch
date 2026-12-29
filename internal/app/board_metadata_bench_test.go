package app

import (
	"fmt"
	"math/rand"
	"reflect"
	"testing"
	"time"
)

func boardOrderFixture() (int64, []Row) {
	n := time.Date(2026, 12, 14, 11, 0, 10, 0, time.UTC).Unix()
	st := []string{"GCDK", "LDWNE", "SMONT", "SIDNY", "BTSTN"}
	var rr []Row
	for i := 0; i < 42; i++ {
		for j, c := range st {
			rr = append(rr, Row{Code: fmt.Sprintf("E%03d", i+100), Date: "14 Dec 2026", Station: c, Direction: "Northbound", Kind: "DART", Origin: "Bray", Destination: "Howth", Late: "3", ServerTime: fmt.Sprintf("2026-12-14T11:00:%02d", j), A: n + int64(100+30*j), D: n + int64(120+30*j)})
		}
	}
	return n, rr
}
func BenchmarkBoardMetadataBatch(b *testing.B) {
	n, rr := boardOrderFixture()
	q := NewTracker()
	q.ingestBoards(rr, n)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		q.ingestBoards(rr, n)
	}
}
func TestBoardMetadataPermutations(t *testing.T) {
	n, rr := boardOrderFixture()
	rr = rr[:5]
	rr[0].Direction = "Southbound"
	rr[0].Kind = "Train"
	rr[0].Late = "15"
	rr[2].Origin = ""
	rr[2].Destination = ""
	// Duplicate same-station, same-clock row with different metadata.
	dup := rr[3]
	dup.Late = "10"
	dup.LastLocation = "older duplicate"
	rr = append(rr, dup)
	expected := NewTracker()
	expected.ingestBoards(rr, n)
	id := trainID(rr[0].Code, rr[0].Date, n)
	for seed := int64(0); seed < 100; seed++ {
		rows := append([]Row(nil), rr...)
		rng := rand.New(rand.NewSource(seed))
		rng.Shuffle(len(rows), func(i, j int) { rows[i], rows[j] = rows[j], rows[i] })
		q := NewTracker()
		q.ingestBoards(rows, n)
		a, b := expected.Trains[id], q.Trains[id]
		if a.Direction != b.Direction || a.Kind != b.Kind || a.Origin != b.Origin || a.Destination != b.Destination || a.Delay != b.Delay || !reflect.DeepEqual(a.Board, b.Board) {
			t.Fatalf("metadata or station evidence depends on permutation seed %d", seed)
		}
	}
}
