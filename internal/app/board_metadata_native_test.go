package app

import (
	"context"
	"reflect"
	"testing"
	"time"
)

// Reproduce a poll where the latest movement data are retained rather than
// fetched again. The current station requests complete in opposite orders.
func TestBoardMetadataNativeResponseWithRetainedMovement(t *testing.T) {
	t.Setenv("CW_STATE_FILE", "-")
	n := time.Date(2026, 12, 14, 11, 0, 0, 0, time.UTC).Unix()
	for _, tc := range []struct {
		name, code, dir, oldDir, newDir, origin, destination, last string
		stations                                                   []string
	}{
		{"north", "E818", "N", "Southbound", "Northbound", "Bray", "Howth", "Departed Sydney Parade", []string{"SIDNY", "SMONT", "LDWNE", "GCDK", "PERSE"}},
		{"south", "E203", "S", "Northbound", "Southbound", "Howth", "Bray", "Departed Grand Canal Dock", []string{"GCDK", "LDWNE", "SMONT", "SIDNY", "BTSTN"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id := tc.code + "|14 Dec 2026"
			route := []Stop{}
			for i, st := range tc.stations {
				a := n + int64(i*125) - 35
				x := Stop{Code: st, Order: i + 1, Kind: "S", ScheduledA: a - 25, ScheduledD: a + 5}
				if i == 0 {
					x.Arrival = n - 30
					x.Departure = n - 5
				}
				route = append(route, x)
			}
			old := Row{Code: tc.code, Date: "14 Dec 2026", Station: tc.stations[1], Direction: tc.oldDir, Kind: "DART", Origin: tc.destination, Destination: tc.origin, ServerTime: "2026-12-14T10:59:54", LastLocation: tc.last, A: n + 90, D: n + 120}
			latest := old
			latest.Station = tc.stations[2]
			latest.Direction = tc.newDir
			latest.Origin = tc.origin
			latest.Destination = tc.destination
			latest.ServerTime = "2026-12-14T11:00:00"
			latest.A = n + 215
			latest.D = n + 245
			predict := func(rows []Row) cw31Response {
				q := NewTracker()
				x := q.get(old.Code, old.Date, n)
				x.Direction = tc.dir
				x.Kind = "DART"
				x.CurrentStatus = "R"
				x.LastCurrent = n
				x.LastDetail = n - 20
				x.ReportedLat = 53.32
				x.ReportedLon = -6.22
				for _, s := range route {
					x.Stops[s.Code] = s
				}
				q.ingestBoards(rows, n)
				d := diagnostic(Snapshot{Fetched: n, Mode: "live"}, q, nil, FeedStatus{}, time.Now(), 1)
				r := append([]Stop(nil), route...)
				for i := range r {
					r[i].Arrival, r[i].Departure = 0, 0
				}
				eng, err := newCW31(context.Background())
				if err != nil {
					t.Fatal(err)
				}
				result, err := eng.predict(context.Background(), cw31Request{Epoch: n, Available: true, Trains: d.Trains, Routes: map[string][]Stop{id: r}})
				if err != nil {
					t.Fatal(err)
				}
				return result
			}
			a, b := predict([]Row{old, latest}), predict([]Row{latest, old})
			if !a.Available || !b.Available {
				t.Fatalf("forecast unavailable: %t / %t", a.Available, b.Available)
			}
			if !reflect.DeepEqual(a.Windows, b.Windows) {
				t.Fatal("native crossing output changed with board completion order")
			}
			w := a.Windows["serpentine"]
			if len(w) != 1 || len(w[0].Trains) != 1 || w[0].Trains[0].ID != id || w[0].Trains[0].Direction != tc.dir {
				t.Fatalf("retained train missing: %+v", w)
			}
		})
	}
}
