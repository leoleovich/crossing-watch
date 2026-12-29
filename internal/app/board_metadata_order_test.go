package app

import (
	"reflect"
	"testing"
	"time"
)

func TestBoardMetadataNewestProviderRowIndependentOfCompletionOrder(t *testing.T) {
	n := time.Date(2026, 12, 14, 11, 0, 10, 0, time.UTC).Unix()
	older := Row{Code: "E203", Date: "14 Dec 2026", Station: "GCDK", Direction: "Southbound", Kind: "Train", Origin: "Old origin", Destination: "Old destination", Late: "18", ServerTime: "2026-12-14T11:00:00", A: n + 90, D: n + 120}
	newer := Row{Code: "E203", Date: "14 Dec 2026", Station: "LDWNE", Direction: "Northbound", Kind: "DART", Origin: "Bray", Destination: "Howth", Late: "3", ServerTime: "2026-12-14T11:00:05", A: n + 180, D: n + 210}
	eval := func(rows []Row) *TrackedTrain {
		q := NewTracker()
		q.reconcileBoards(rows, []string{"GCDK", "LDWNE"}, n)
		return q.Trains[trainID("E203", "14 Dec 2026", n)]
	}
	a, b := eval([]Row{older, newer}), eval([]Row{newer, older})
	if a == nil || b == nil {
		t.Fatal("missing train")
	}
	if a.Direction != "N" || b.Direction != "N" || a.Kind != "DART" || b.Kind != "DART" || a.Origin != "Bray" || b.Origin != "Bray" || a.Destination != "Howth" || b.Destination != "Howth" || a.Delay != 180 || b.Delay != 180 {
		t.Fatalf("newest source did not win: %s %s %s %s %d vs %s %s %s %s %d", a.Direction, a.Kind, a.Origin, a.Destination, a.Delay, b.Direction, b.Kind, b.Origin, b.Destination, b.Delay)
	}
	if !reflect.DeepEqual(a.Board, b.Board) || len(a.Board) != 2 {
		t.Fatal("station evidence changed")
	}
}

func TestBoardDirectionTiedConflictDoesNotOverwritePrior(t *testing.T) {
	n := time.Date(2026, 12, 14, 11, 0, 10, 0, time.UTC).Unix()
	row := Row{Code: "E203", Date: "14 Dec 2026", Station: "GCDK", Direction: "Southbound", Kind: "DART", Origin: "Howth", Destination: "Bray", Late: "3", ServerTime: "2026-12-14T11:00:00", A: n + 90, D: n + 120}
	q := NewTracker()
	q.ingestBoards([]Row{row}, n)
	x := q.Trains[trainID(row.Code, row.Date, n)]
	next := row
	next.ServerTime = "2026-12-14T11:00:10"
	next.Station = "LDWNE"
	next.Direction = "Northbound"
	next.Origin = ""
	next.Destination = ""
	row.ServerTime = next.ServerTime
	q.ingestBoards([]Row{row, next}, n+10)
	if x.Direction != "S" || x.Origin != "Howth" || x.Destination != "Bray" {
		t.Fatalf("tied contradictory row overwrote valid evidence: %q %q %q", x.Direction, x.Origin, x.Destination)
	}
}

func TestBoardEqualClockExplicitEstimateWins(t *testing.T) {
	n := time.Date(2026, 12, 14, 11, 0, 10, 0, time.UTC).Unix()
	accurate := Row{Code: "E203", Date: "14 Dec 2026", Station: "GCDK", Direction: "Southbound", Kind: "DART", ServerTime: "2026-12-14T11:00:00", A: n + 90, D: n + 120}
	fallback := accurate
	fallback.FallbackA = true
	fallback.FallbackD = true
	fallback.A = n + 900
	fallback.D = n + 900
	for _, rows := range [][]Row{{accurate, fallback}, {fallback, accurate}} {
		q := NewTracker()
		q.ingestBoards(rows, n)
		x := q.Trains[trainID(accurate.Code, accurate.Date, n)]
		if x.Board["GCDK"].A != accurate.A || x.Board["GCDK"].FallbackA {
			t.Fatalf("explicit board clock replaced by fallback: %+v", x.Board["GCDK"])
		}
	}
}
