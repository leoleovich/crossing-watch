package native

import (
	"context"
	"testing"
	"time"
)

func sourceDirectionFixture(n int64, direction string) Train {
	clock := time.Unix(n, 0).UTC().Format(time.RFC3339)
	return Train{
		ID: "E900|fixture", Code: "E900", Kind: "DART", Direction: direction, Origin: "Bray", Destination: "Howth", CurrentStatus: "R",
		LastCurrent: n, LastDetail: n, LastLocation: "SIDNY", LastEvent: n - 30, ReportedLat: 53.3206, ReportedLon: -6.2111,
		Stops: []Stop{
			{Code: "BTSTN", Kind: "S", Order: 1, Arrival: n - 150, Departure: n - 120, ScheduledA: n - 150, ScheduledD: n - 120},
			{Code: "SIDNY", Kind: "S", Order: 2, Arrival: n - 30, Departure: n - 1000, ScheduledA: n - 30, ScheduledD: n},
			{Code: "SMONT", Kind: "S", Order: 3, ScheduledA: n + 90, ScheduledD: n + 120},
			{Code: "LDWNE", Kind: "S", Order: 4, ScheduledA: n + 210, ScheduledD: n + 240},
		},
		Boards: []Board{{Station: "SIDNY", Seen: n, SourceTime: clock, LastLocation: "Arrived Sydney Parade"}},
	}
}

func TestSourceChronologyPrecedesDirectionInference(t *testing.T) {
	const n int64 = 1800000000
	for _, rawDirection := range []string{"", "S", "N"} {
		row := sourceDirectionFixture(n, rawDirection)
		e := &Engine{day: &Day{State: NewState(), names: map[string]string{"Sydney Parade": "SIDNY"}}}
		request := Request{Epoch: n, Available: true, Trains: []Train{row}}
		q := e.day.sanitizeMovementRequest(request, float64(n), true)
		if q.Trains[0].Direction != rawDirection || q.Trains[0].Stops[1].Departure != 0 || request.Trains[0].Stops[1].Departure != n-1000 {
			t.Fatalf("raw input mutated or inconsistent departure retained: dir %q", rawDirection)
		}
		candidate := q.Trains[0]
		candidate.Direction = "N"
		if !confirmedFutureCrossingDirection(candidate, n, nil) {
			t.Fatal("valid independent direction proof still blocked")
		}
		q, corrected := e.correctInputDirections(q)
		q, resolved := e.resolveUnclassifiedDirections(q, nil)
		if q.Trains[0].Direction != "N" {
			t.Fatalf("independent direction not recovered from coherent source: %q, correction %v resolution %v", rawDirection, corrected, resolved)
		}
		// A stale carried row must lose exactly the quarantined value; it
		// does not become fresh position or direction evidence.
		row.LastCurrent = n - 301
		q = e.day.sanitizeMovementRequest(Request{Epoch: n + 90, Available: true, Trains: []Train{row}}, float64(n+90), false)
		if q.Trains[0].Stops[1].Departure != 0 || q.Trains[0].LastCurrent != n-301 {
			t.Fatal("carried bad stamp returned or stale clock renewed")
		}
	}
}

func TestEngineDirectionRecoveryWithContradictedDeparture(t *testing.T) {
	const n int64 = 1800000000
	for _, direction := range []string{"", "S"} {
		row := sourceDirectionFixture(n, direction)
		e, err := NewEngine()
		if err != nil {
			t.Fatal(err)
		}
		req := Request{Epoch: n, Available: true, Trains: []Train{row}, Routes: map[string][]Stop{row.ID: row.Stops}}
		got, err := e.Predict(context.Background(), req)
		if err != nil {
			t.Fatal(err)
		}
		if !got.Available || e.day.State.Meta[row.ID].Direction != "N" {
			t.Fatalf("coherent current service lost direction before forecast: raw %q state %+v", direction, e.day.State.Meta[row.ID])
		}
		shown := false
		for _, windows := range got.Windows {
			for _, w := range windows {
				if w.Unavailable {
					continue
				}
				for _, member := range w.Members {
					if member.ID == row.ID && member.Direction == "N" && member.ETA > n && member.ETA <= n+1800 {
						shown = true
					}
				}
			}
		}
		if !shown {
			t.Fatal("recovered direction did not restore a future train forecast")
		}
		if len(e.day.State.Stamps[row.ID][Key{Code: "SIDNY", Event: "D"}]) != 0 || row.Stops[1].Departure != n-1000 {
			t.Fatal("contradicted departure remained or raw feed was modified")
		}
	}
}

func TestEngineDirectionRecoveryWithContradictedDownstreamPair(t *testing.T) {
	const n int64 = 1800000000
	for _, direction := range []string{"", "S"} {
		row := Train{ID: "E901|fixture", Code: "E901", Kind: "DART", Direction: direction, Origin: "Bray", Destination: "Howth", CurrentStatus: "R",
			LastCurrent: n, LastDetail: n, LastLocation: "BTSTN", LastEvent: n - 30, ReportedLat: 53.3099, ReportedLon: -6.1950,
			Stops: []Stop{
				{Code: "BROCK", Kind: "S", Order: 1, Arrival: n - 180, Departure: n - 150, ScheduledA: n - 180, ScheduledD: n - 150},
				{Code: "BTSTN", Kind: "S", Order: 2, Arrival: n - 30, ScheduledA: n - 30, ScheduledD: n},
				{Code: "SIDNY", Kind: "S", Order: 3, Arrival: n - 750, Departure: n - 735, ScheduledA: n + 150, ScheduledD: n + 180},
				{Code: "SMONT", Kind: "S", Order: 4, ScheduledA: n + 270, ScheduledD: n + 300},
				{Code: "LDWNE", Kind: "S", Order: 5, ScheduledA: n + 390, ScheduledD: n + 420},
			},
		}
		clock := time.Unix(n, 0).UTC().Format(time.RFC3339)
		row.Boards = []Board{
			{Station: "SIDNY", Seen: n, SourceTime: clock, LastLocation: "Arrived Booterstown", ExpectedArrival: n + 150},
			{Station: "SMONT", Seen: n, SourceTime: clock, LastLocation: "Arrived Booterstown", ExpectedArrival: n + 270},
		}
		e, err := NewEngine()
		if err != nil {
			t.Fatal(err)
		}
		req := Request{Epoch: n, Available: true, Trains: []Train{row}, Routes: map[string][]Stop{row.ID: row.Stops}}
		got, err := e.Predict(context.Background(), req)
		if err != nil {
			t.Fatal(err)
		}
		if !got.Available || e.day.State.Meta[row.ID].Direction != "N" {
			t.Fatalf("coherent current service lost direction before forecast: raw %q state %+v", direction, e.day.State.Meta[row.ID])
		}
		shown := false
		for _, windows := range got.Windows {
			for _, w := range windows {
				if w.Unavailable {
					continue
				}
				for _, member := range w.Members {
					if member.ID == row.ID && member.Direction == "N" && member.ETA > n && member.ETA <= n+1800 {
						shown = true
					}
				}
			}
		}
		if !shown {
			t.Fatal("recovered direction did not restore a future train forecast")
		}
		for _, phase := range []string{"A", "D"} {
			if len(e.day.State.Stamps[row.ID][Key{Code: "SIDNY", Event: phase}]) != 0 {
				t.Fatal("contradicted downstream stamp retained")
			}
		}
		if row.Stops[2].Arrival != n-750 || row.Stops[2].Departure != n-735 {
			t.Fatal("raw feed modified")
		}
	}
}

func TestSourceChronologyUsesRequestOffsetBeforeIngest(t *testing.T) {
	const n int64 = 1800000000
	const offset = 3600
	row := sourceDirectionFixture(n, "")
	row.Boards[0].SourceTime = time.Unix(n+offset, 0).UTC().Format(time.RFC3339)
	d := &Day{State: NewState(), names: map[string]string{"Sydney Parade": "SIDNY"}, boardOffset: -3600}
	q := d.sanitizeMovementRequest(Request{Epoch: n, UTCOffset: offset, Available: true, Trains: []Train{row}}, float64(n+offset), true)
	if q.Trains[0].Stops[1].Departure != 0 || q.Trains[0].Direction != "" || !d.State.ContradictedStamps[row.ID][Key{Code: "SIDNY", Event: "D"}][float64(n-1000+offset)] {
		t.Fatal("source proof used stale board offset or assigned direction")
	}
}
