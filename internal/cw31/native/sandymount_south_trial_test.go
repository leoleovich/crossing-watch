package native

import (
	"reflect"
	"testing"
)

func TestSandymountSouthBoardStart(t *testing.T) {
	id := "E-synthetic"
	issue := 1000.0
	b := Board{Station: "LDWNE", LastLocation: "Departed Grand Canal Dock", Seen: 999, ExpectedArrival: 1040}
	train := Train{ID: id, Direction: "S", Kind: "DART", Boards: []Board{b}}
	wantStock := GateWindow{Start: 1069, End: 1250, IDs: []string{id}}
	for _, tc := range []struct {
		name      string
		prev      float64
		age       int64
		direction string
		want      float64
	}{
		{"exact anchor", 980, 999, "S", 1040}, {"protect 20 second opening", 1035, 999, "S", 1055},
		{"ignore stale board", 980, 900, "S", 1069}, {"ignore northbound", 980, 999, "N", 1069},
	} {
		tr := train
		tr.Boards = append([]Board(nil), train.Boards...)
		tr.Boards[0].Seen = tc.age
		tr.Direction = tc.direction
		prev := GateWindow{Start: tc.prev - 50, End: tc.prev, IDs: []string{"old"}}
		w := []GateWindow{prev, wantStock}
		trySandymountSouthBoardStart(issue, 0, w, map[string]Train{id: tr})
		want := wantStock
		want.Start = tc.want
		if !reflect.DeepEqual(w[0], prev) || !reflect.DeepEqual(w[1], want) {
			t.Fatalf("%s: got %+v want %+v", tc.name, w[1], want)
		}
	}
}
