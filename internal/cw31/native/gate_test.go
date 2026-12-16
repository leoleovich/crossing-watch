package native

import (
	"math"
	"math/rand"
	"testing"
)

func TestGateCyclesSeparateFollowingAndJoinOpposing(t *testing.T) {
	const now = 1800000000
	in := GateInput{
		Issue: now, Theta: .6,
		Directions: map[string]string{"first": "S", "second": "S", "opposing": "N"},
		Forecasts:  map[string]map[Key]Estimate{},
	}
	for id, offset := range map[string]float64{"first": 300, "second": 340, "opposing": 390} {
		at := now + offset
		in.Forecasts[id] = map[Key]Estimate{{"cx", "lansdowne"}: {at, at - 5, at + 5, 10}}
	}
	w, held := GateForecast(in)
	a := w["lansdowne"]
	if len(a) != 2 || a[0].Unsupported || a[1].Unsupported || len(a[0].IDs) != 2 || a[0].IDs[0] != "first" || a[0].IDs[1] != "opposing" || a[1].IDs[0] != "second" {
		t.Fatalf("want opposing pair followed by one train, got %+v", a)
	}
	if a[1].Start-a[0].End < gateMinOpen || held["lansdowne"]["second"] != a[1].Start+50 {
		t.Fatalf("gap or held passage mismatch: %+v / %+v", a, held)
	}
}

func TestGateObservedPassageAndTrigger(t *testing.T) {
	const now = 1800000000
	st := map[Key]float64{{"SIDNY", "D"}: now - 60, {"SMONT", "D"}: now + 20, {"SMONT", "A"}: now}
	got, ok := VisiblePassage("N", "sandymount", st)
	want := float64(now-60) + 60*((CX["sandymount"]-ST["SIDNY"])/(ST["SMONT"]-ST["SIDNY"]))
	if !ok || math.Abs(got-want) > 1e-6 {
		t.Fatalf("got %v/%v want %v", got, ok, want)
	}
	delete(st, Key{"SIDNY", "D"})
	if _, ok := VisiblePassage("N", "sandymount", st); ok {
		t.Fatal("unbracketed stamp cannot establish passage")
	}
	st[Key{"SIDNY", "A"}] = now - 70
	delete(st, Key{"SMONT", "A"})
	got, ok = VisiblePassage("N", "sandymount", st)
	want = float64(now+20-30) - (1-(CX["sandymount"]-ST["SIDNY"])/(ST["SMONT"]-ST["SIDNY"]))*90
	if !ok || math.Abs(got-want) > 1e-6 {
		t.Fatalf("fallback got %v/%v want %v", got, ok, want)
	}

	in := GateInput{
		Issue: now, Theta: .6, Directions: map[string]string{"E1": "S", "E2": "S"},
		Forecasts: map[string]map[Key]Estimate{
			"E1": {{"cx", "lansdowne"}: {now + 30, now + 25, now + 35, 10}},
			"E2": {{"cx", "lansdowne"}: {now + 60, now + 55, now + 65, 10}},
		},
		Stamps: map[string]map[Key]float64{"E2": {{"GCDK", "A"}: now - 10}},
	}
	w, h := GateForecast(in)
	if len(w["lansdowne"]) != 1 || !w["lansdowne"][0].Unsupported || len(h["lansdowne"]) != 0 {
		t.Fatalf("locked follower should remain in an unavailable span: %v, %v", w, h)
	}
}

func TestGateObservedTriggerPull(t *testing.T) {
	const now = 1800000000
	in := GateInput{Issue: now, Theta: .6, Directions: map[string]string{"X": "N"}, Forecasts: map[string]map[Key]Estimate{"X": {
		{"cx", "merrion"}:    {now - 200, now - 205, now - 195, 5},
		{"cx", "sydney"}:     {now - 100, now - 105, now - 95, 5},
		{"cx", "sandymount"}: {now + 98, now + 93, now + 103, 5},
		{"cx", "serpentine"}: {now + 80, now + 75, now + 85, 5},
		{"cx", "lansdowne"}:  {now + 130, now + 125, now + 135, 5},
	}}, Stamps: map[string]map[Key]float64{"X": {{"SIDNY", "D"}: now - 20}}}
	w, h := GateForecast(in)
	actual := h["sandymount"]["X"]
	if math.Abs(actual-(float64(now+80)-gateTravel("sandymount", "serpentine"))) > 1e-6 {
		t.Fatalf("incorrect pull: %v", h)
	}
	if _, changed := h["serpentine"]["X"]; changed || w["serpentine"][0].Start != now+5 {
		t.Fatalf("pulled the anchor: %v / %v", w, h)
	}
	in.Forecasts["X"][Key{"cx", "serpentine"}] = Estimate{now - 50, now - 55, now - 45, 5}
	w, h = GateForecast(in)
	if w["sandymount"][0].End <= now {
		t.Fatalf("stale trigger removed upcoming train: %v, %v", w, h)
	}
}

func TestGateMaintainsRouteAndOneOrTwoSupportedTrains(t *testing.T) {
	const now = 1800000000
	r := rand.New(rand.NewSource(7))
	off := []float64{0, 45, 100, 200, 290}
	for q := 0; q < 150; q++ {
		in := GateInput{Issue: now, Theta: .6, Directions: map[string]string{}, Forecasts: map[string]map[Key]Estimate{}}
		for _, dn := range []string{"S", "N"} {
			k := 0
			for x := r.Float64()*400 - 200; x < 1500; x += r.Float64()*120 + 140 {
				id := dn + string(rune('A'+k))
				k++
				in.Directions[id] = dn
				in.Forecasts[id] = map[Key]Estimate{}
				for i, cx := range gateRoute(dn) {
					a := now + x + off[i] + r.Float64()*16 - 8
					in.Forecasts[id][Key{"cx", cx}] = Estimate{a, a - 5, a + 5, 5}
				}
			}
		}
		w, h := GateForecast(in)
		eta := func(cx, id string) float64 {
			if v, ok := h[cx][id]; ok {
				return v
			}
			return in.Forecasts[id][Key{"cx", cx}][0]
		}
		for id, dn := range in.Directions {
			route := gateRoute(dn)
			for i := 1; i < len(route); i++ {
				a, b := route[i-1], route[i]
				if eta(b, id)-eta(a, id) < gateTravel(a, b)-1e-6 {
					t.Fatalf("route reversed or impossible %s from %s to %s", id, a, b)
				}
			}
		}
		for cx, ws := range w {
			seen := map[string]bool{}
			for i, x := range ws {
				if i > 0 && x.Start-ws[i-1].End < gateMinOpen-1e-6 {
					t.Fatalf("infeasible gap at %s: %+v", cx, ws)
				}
				if !x.Unsupported && (len(x.IDs) > 2 || len(x.IDs) == 2 && in.Directions[x.IDs[0]] == in.Directions[x.IDs[1]]) {
					t.Fatalf("invalid group: %+v", x)
				}
				for _, id := range x.IDs {
					if seen[id] || !x.Unsupported && (eta(cx, id) < x.Start || eta(cx, id) >= x.End) {
						t.Fatalf("bad gate ETA for %s at %s: %+v", id, cx, x)
					}
					seen[id] = true
				}
			}
			if len(seen) != len(in.Directions) {
				t.Fatalf("lost a train in %s", cx)
			}
		}
	}
}
