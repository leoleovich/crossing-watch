package native

import (
	"testing"
	"time"
)

func TestDropoutRetainsApproachWithDistinctFutureDatedService(t *testing.T) {
	n := time.Date(2026, 12, 12, 0, 1, 0, 0, time.UTC).Unix()
	a := Train{ID: "E901|11 Dec 2026", Code: "E901", Direction: "S", Kind: "DART", CurrentStatus: "R"}
	b := Train{ID: "E902|12 Dec 2026", Code: "E902", Direction: "N", Kind: "DART", CurrentStatus: "R"}
	f := Train{ID: "E901|12 Dec 2026", Code: "E901", Direction: "S", Kind: "DART", CurrentStatus: "N", LastDetail: n, Origin: "Malahide", Destination: "Dublin Connolly"}
	newState := func() dropoutState {
		// Only an already validated observed approach enters the track; original expiry stays fixed.
		d := dropoutState{tracks: map[string]dropoutTrack{a.ID: {train: a, seen: n, passes: map[string]int64{"serpentine": n + 390}}}}
		return d
	}
	future := []Stop{{Code: "MHIDE", Kind: "O", Order: 1, ScheduledD: n + 3600}, {Code: "CNLLY", Kind: "T", Order: 2, ScheduledA: n + 4800}}
	for name, change := range map[string]func(*Request){
		"distinct scheduled":          func(*Request) {},
		"running replacement":         func(q *Request) { q.Trains[1].CurrentStatus = "R" },
		"already seen movement":       func(q *Request) { q.Trains[1].Stops = []Stop{{Code: "MHIDE", Departure: n}} },
		"route stale":                 func(q *Request) { q.Trains[1].LastDetail = n - 300 },
		"no route":                    func(q *Request) { q.Routes = nil },
		"departs soon":                func(q *Request) { q.Routes[f.ID][0].ScheduledD = n + 100 },
		"board contradicts future":    func(q *Request) { q.Trains[1].Boards = []Board{{Seen: n, LastLocation: "Departed Malahide"}} },
		"location contradicts future": func(q *Request) { q.Trains[1].LastLocation = "Departed Malahide" },
		"route contradicts future":    func(q *Request) { q.Routes[f.ID][0].Departure = n },
		"unknown destination":         func(q *Request) { q.Trains[1].Destination = "" },
		"only future row":             func(q *Request) { q.Trains = q.Trains[1:] },
	} {
		t.Run(name, func(t *testing.T) {
			d := newState()
			q := Request{Epoch: n + 45, Available: true, Trains: []Train{b, f}, Routes: map[string][]Stop{f.ID: append([]Stop(nil), future...)}}
			change(&q)
			rows, kept := d.restore(q)
			if name == "distinct scheduled" {
				if len(rows) != 3 || rows[2].ID != a.ID || kept[a.ID]["serpentine"] != n+390 || d.tracks[a.ID].seen != n {
					t.Fatal("distinct future route suppressed genuine approach")
				}
			} else if len(kept) != 0 || len(rows) != len(q.Trains) {
				t.Fatal("unproved carry", name)
			}
		})
	}
}
