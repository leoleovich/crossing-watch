package native

import (
	"testing"
	"time"
)

func TestMissingDirectionRetentionIsBounded(t *testing.T) {
	n := time.Date(2026, 12, 14, 11, 0, 0, 0, time.UTC).Unix()
	for _, tc := range []struct {
		name   string
		change func(*Train, *Engine, *dropoutTrack)
		want   bool
	}{
		{"same service fresh row", func(*Train, *Engine, *dropoutTrack) {}, true},
		{"expired prior", func(x *Train, e *Engine, p *dropoutTrack) { p.seen = n - 301 }, false},
		{"stale current", func(x *Train, e *Engine, p *dropoutTrack) { x.LastCurrent = n - 91 }, false},
		{"route changed", func(x *Train, e *Engine, p *dropoutTrack) { x.Destination = "Bray" }, false},
		{"actual order contradicted", func(x *Train, e *Engine, p *dropoutTrack) {
			x.Stops[1].Arrival = n - 150
			x.Stops[1].Departure = n - 140
		}, false},
		{"no pending crossing", func(x *Train, e *Engine, p *dropoutTrack) { p.passes = map[string]int64{"serpentine": n - 26} }, false},
		{"explicit direction not overwritten", func(x *Train, e *Engine, p *dropoutTrack) { x.Direction = "S" }, false},
		{"cancelled", func(x *Train, e *Engine, p *dropoutTrack) { e.dropout.cancelled = map[string]int64{x.ID: n} }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			x := confirmedDirectionFixture(n)
			x.ID = "E000|fixture"
			x.Kind = "DART"
			x.Code = "E000"
			x.Origin = "Bray"
			x.Destination = "Howth"
			x.ReportedLat = 53.3206
			x.ReportedLon = -6.21112
			old := x
			old.LastCurrent = n - 45
			old.LastDetail = n - 45
			// Prior actual marker was at the previous issue, not later.
			old.Stops = append([]Stop(nil), x.Stops...)
			old.Stops[1].Arrival = n - 75
			old.Stops[1].Departure = n - 50
			p := dropoutTrack{train: old, seen: n - 45, passes: map[string]int64{"serpentine": n + 150}}
			d := &Day{State: NewState()}
			d.State.Meta[x.ID] = TrainMeta{Code: x.Code, Direction: "N", Origin: x.Origin, Destination: x.Destination}
			e := &Engine{day: d, dropout: dropoutState{tracks: map[string]dropoutTrack{}}}
			x.Direction = ""
			x.LastDetail = n - 200
			tc.change(&x, e, &p)
			e.dropout.tracks[x.ID] = p
			req := Request{Epoch: n, Available: true, Trains: []Train{x}}
			next, proof, keep := e.retainMissingFromTrack(req, nil)
			if req.Trains[0].Direction != x.Direction {
				t.Fatal("raw train modified")
			}
			if !tc.want {
				if len(keep) != 0 || len(proof) != 0 || next.Trains[0].Direction != x.Direction {
					t.Fatal("weak proof accepted")
				}
				return
			}
			if len(keep) != 1 || proof[x.ID] != "N" || next.Trains[0].Direction != "N" {
				t.Fatal("valid continuation rejected")
			}
			// Simulate a normal observe update, then restore the original proof clock.
			renewed := p
			renewed.seen = n
			e.dropout.tracks[x.ID] = renewed
			e.preserveRetainedDirectionTracks(keep, Result{Epoch: n, Windows: map[string][]Window{"serpentine": {{Members: []Member{{ID: x.ID, Direction: "N"}}}}}})
			if e.dropout.tracks[x.ID].seen != p.seen {
				t.Fatal("missing field renewed proof clock")
			}
		})
	}
}

func TestConflictingDirectionRetentionRequiresCurrentRouteAndPosition(t *testing.T) {
	n := time.Date(2026, 12, 14, 11, 0, 0, 0, time.UTC).Unix()
	for _, name := range []string{"corroborated", "short route", "unknown position", "expired track", "opposite movement", "changed endpoint", "no pending crossing"} {
		t.Run(name, func(t *testing.T) {
			x := confirmedDirectionFixture(n)
			x.ID = "E000|fixture"
			x.Kind = "DART"
			x.Code = "E000"
			x.Origin = "Bray"
			x.Destination = "Howth"
			x.ReportedLat, x.ReportedLon = 53.3206, -6.21112
			old := x
			old.LastCurrent = n - 45
			old.LastDetail = n - 45
			old.Stops = append([]Stop(nil), x.Stops...)
			old.Stops[1].Arrival = n - 75
			old.Stops[1].Departure = n - 50
			p := dropoutTrack{train: old, seen: n - 45, passes: map[string]int64{"serpentine": n + 150}}
			d := &Day{State: NewState()}
			d.State.Meta[x.ID] = TrainMeta{Code: x.Code, Direction: "N", Origin: x.Origin, Destination: x.Destination}
			e := &Engine{day: d, dropout: dropoutState{tracks: map[string]dropoutTrack{}}}
			x.Direction = "S"
			x.LastDetail = n - 200
			switch name {
			case "short route":
				x.Stops = x.Stops[:2]
			case "unknown position":
				x.ReportedLat, x.ReportedLon = 0, 0
			case "expired track":
				p.seen = n - 301
			case "opposite movement":
				x.Stops[1].Arrival = n - 180
				x.Stops[1].Departure = n - 150
			case "changed endpoint":
				x.Destination = "Bray"
			case "no pending crossing":
				p.passes = map[string]int64{"serpentine": n - 26}
			}
			e.dropout.tracks[x.ID] = p
			req := Request{Epoch: n, Available: true, Trains: []Train{x}}
			next, resolved, corrected, keep := e.retainDirectionFromTrack(req, nil, nil, true)
			if req.Trains[0].Direction != "S" || len(resolved) != 0 {
				t.Fatal("raw field or provenance modified")
			}
			if name == "corroborated" {
				if next.Trains[0].Direction != "N" || corrected[x.ID] != "N" || len(keep) != 1 {
					t.Fatal("corroborated direction not retained")
				}
				if keep[x.ID].seen != p.seen {
					t.Fatal("proof clock renewed")
				}
			} else if next.Trains[0].Direction != "S" || len(corrected) != 0 || len(keep) != 0 {
				t.Fatal("weak conflict proof accepted")
			}
		})
	}
}
