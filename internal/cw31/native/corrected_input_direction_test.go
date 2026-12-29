package native

import (
	"testing"
	"time"
)

func TestCorrectInputDirectionRequiresIndependentEvidence(t *testing.T) {
	n := time.Date(2026, 12, 14, 11, 0, 0, 0, time.UTC).Unix()
	for _, tc := range []struct {
		name   string
		prior  string
		change func(*Train, *Engine)
		want   bool
	}{
		{"new scheduled service", "", func(*Train, *Engine) {}, true},
		{"known correct prior", "S", func(*Train, *Engine) {}, true},
		{"agrees with known wrong prior but no actual", "N", func(*Train, *Engine) {}, false},
		{"no boards", "", func(x *Train, e *Engine) { x.Boards = nil }, false},
		{"cancelled", "", func(x *Train, e *Engine) { e.dropout.cancelled = map[string]int64{x.ID: n} }, false},
		{"stale issue", "", func(x *Train, e *Engine) { e.day.State.Boards = []BoardIssue{{At: float64(n + 1)}} }, false},
		{"invalid explicit direction", "", func(x *Train, e *Engine) { x.Direction = "" }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			x := scheduledProofFixture(n)
			x.Direction = "N"
			d := &Day{State: NewState(), names: map[string]string{"Dublin Connolly": "CNLLY"}}
			if tc.prior != "" {
				d.State.Meta[x.ID] = TrainMeta{Direction: tc.prior}
			}
			e := &Engine{day: d}
			tc.change(&x, e)
			raw := Request{Epoch: n, Available: true, Trains: []Train{x}}
			next, proof := e.correctInputDirections(raw)
			if raw.Trains[0].Direction != x.Direction {
				t.Fatal("raw input mutated")
			}
			if tc.want {
				if next.Trains[0].Direction != "S" || proof[x.ID] != "S" {
					t.Fatalf("missing proof %v %v", next.Trains[0].Direction, proof)
				}
			} else if len(proof) != 0 || next.Trains[0].Direction != x.Direction {
				t.Fatalf("weak evidence accepted: %v", proof)
			}
		})
	}
}

func TestConflictingDirectionWithEstablishedBoardAndPositionProof(t *testing.T) {
	const n int64 = 1000
	const id = "E000|fixture"
	for _, name := range []string{"corroborated", "missing board", "coordinate mismatch", "stale current", "route changed", "matching provider field", "new identity"} {
		t.Run(name, func(t *testing.T) {
			old := TrainMeta{Code: "E000", Direction: "N", Origin: "Bray", Destination: "Howth"}
			d := &Day{State: NewState(), Routes: map[string]Route{"E000": {Seq: []string{"BTSTN", "SIDNY", "SMONT", "LDWNE", "GCDK"}}}, names: map[string]string{"Sydney Parade": "SIDNY"}}
			d.State.Meta[id] = old
			b1, b2 := boardAt(n-10, "Departed Sydney Parade"), boardAt(n-10, "Departed Sydney Parade")
			b1.Station, b1.Seen, b1.ExpectedArrival = "SMONT", n-5, n+80
			b2.Station, b2.Seen, b2.ExpectedArrival = "GCDK", n-5, n+240
			tr := Train{ID: id, Code: "E000", Direction: "S", Kind: "DART", Origin: "Bray", Destination: "Howth", CurrentStatus: "R", LastCurrent: n - 5, ReportedLat: 53.3206, ReportedLon: -6.21112, Boards: []Board{b1, b2}}
			switch name {
			case "missing board":
				tr.Boards = tr.Boards[:1]
			case "coordinate mismatch":
				tr.ReportedLat, tr.ReportedLon = 53.3347, -6.2298
			case "stale current":
				tr.LastCurrent = n - 61
			case "route changed":
				tr.Destination = "Bray"
			case "matching provider field":
				tr.Direction = "N"
			case "new identity":
				delete(d.State.Meta, id)
			}
			e := &Engine{day: d}
			req := Request{Epoch: n, Available: true, Trains: []Train{tr}}
			out, proof := e.correctInputDirections(req)
			if req.Trains[0].Direction != tr.Direction {
				t.Fatal("raw direction field modified")
			}
			if name == "corroborated" {
				if out.Trains[0].Direction != "N" || proof[id] != "N" {
					t.Fatal("independent board proof for established direction not used")
				}
			} else if len(proof) != 0 || out.Trains[0].Direction != tr.Direction {
				t.Fatal("weak corroboration changed direction")
			}
		})
	}
}
