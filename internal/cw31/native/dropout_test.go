package native

import "testing"

func dropoutFixture(t *testing.T) (dropoutState, Train, Train, int64) {
	t.Helper()
	n := int64(10000)
	a := Train{ID: "E901|service", Code: "E901", Direction: "S", Kind: "DART", CurrentStatus: "R", Boards: []Board{{Seen: n, LastLocation: "Departed Pearse"}}}
	b := Train{ID: "E902|service", Code: "E902", Direction: "N", Kind: "DART", CurrentStatus: "R"}
	d := dropoutState{}
	out := Result{Windows: map[string][]Window{"serpentine": {{Start: n + 60, End: n + 420, Members: []Member{{ID: a.ID, ETA: n + 390}}}}}}
	d.observe(n, 0, []Train{a, b}, out, map[string]map[Key]float64{a.ID: {{Code: "PERSE", Event: "D"}: float64(n - 30)}})
	if len(d.tracks) != 1 {
		t.Fatal("fixture did not admit exactly one train")
	}
	return d, a, b, n
}

func TestDropoutRetainsRecentMovementButDoesNotRefreshItsClock(t *testing.T) {
	d, a, b, n := dropoutFixture(t)
	for _, elapsed := range []int64{45, 90, 135, 150, 225, 300} {
		got, crosses := d.restore(Request{Epoch: n + elapsed, Available: true, Trains: []Train{b}})
		if len(got) != 2 || got[1].ID != a.ID || len(got[1].Boards) != 1 || got[1].Boards[0].Seen != n || crosses[a.ID]["serpentine"] != n+390 {
			t.Fatalf("short dropout not carried with original clocks: %+v %+v", got, crosses)
		}
		d.observe(n+elapsed, 0, []Train{b}, Result{}, nil)
	}
	if got, _ := d.restore(Request{Epoch: n + 301, Available: true, Trains: []Train{b}}); len(got) != 1 {
		t.Fatal("injected train extended its own expiry")
	}
}

func TestDropoutDoesNotRestoreCancellationReplacementOrOutage(t *testing.T) {
	for name, set := range map[string]func(*Request, Train, int64){
		"cancelled":                  func(q *Request, a Train, _ int64) { q.Cancelled = []string{a.ID} },
		"rejected by input filter":   func(q *Request, a Train, _ int64) { q.ExcludeCarry = []string{a.ID} },
		"code reassigned":            func(q *Request, a Train, _ int64) { a.ID = "E901|next"; q.Trains = append(q.Trains, a) },
		"whole feed unavailable":     func(q *Request, _ Train, _ int64) { q.Available = false },
		"whole feed empty":           func(q *Request, _ Train, _ int64) { q.Trains = nil },
		"predicted passage finished": func(q *Request, _ Train, n int64) { q.Epoch = n + 51 },
	} {
		t.Run(name, func(t *testing.T) {
			d, a, b, n := dropoutFixture(t)
			q := Request{Epoch: n + 45, Available: true, Trains: []Train{b}}
			set(&q, a, n)
			if name == "predicted passage finished" {
				h := d.tracks[a.ID]
				h.passes["serpentine"] = n + 25
				d.tracks[a.ID] = h
			}
			d.cancel(q)
			got, kept := d.restore(q)
			if len(kept) != 0 || len(got) != len(q.Trains) {
				t.Fatal("unjustified train continuation")
			}
		})
	}
}

func TestDropoutCacheNeedsPhysicalProgressNotSchedules(t *testing.T) {
	for name, move := range map[string]map[Key]float64{
		"no observed move":        nil,
		"stale move":              {{Code: "PERSE", Event: "D"}: 9800},
		"already beyond crossing": {{Code: "SMONT", Event: "A"}: 9990},
	} {
		t.Run(name, func(t *testing.T) {
			d, a, _, n := dropoutFixture(t)
			d.observe(n, 0, []Train{a}, Result{Windows: map[string][]Window{"serpentine": {{Members: []Member{{ID: a.ID, ETA: n + 130}}}}}}, map[string]map[Key]float64{a.ID: move})
			if _, ok := d.tracks[a.ID]; ok {
				t.Fatal("saved an unconfirmed approaching train")
			}
		})
	}
}

func TestCarriedConflictRequiresRetryWithoutDropouts(t *testing.T) {
	carry := map[string]map[string]int64{"held": {"serpentine": 90}}
	w := map[string][]GateWindow{"serpentine": {{Start: 1, End: 150, IDs: []string{"real", "peer"}, Unsupported: true}}}
	if hasCarriedConflict(w, carry) {
		t.Fatal("unrelated conflict changed dropout decision")
	}
	w["serpentine"][0].IDs = append(w["serpentine"][0].IDs, "held")
	if !hasCarriedConflict(w, carry) {
		t.Fatal("a carried train can blank an existing cycle")
	}
}

func TestDropoutIgnoresFinishedTrainsWhenCheckingOutage(t *testing.T) {
	d, a, b, n := dropoutFixture(t)
	for _, id := range []string{"E903|service", "E904|service", "E905|service", "E906|service"} {
		x := a
		x.ID = id
		d.tracks[id] = dropoutTrack{train: x, seen: n, passes: map[string]int64{"serpentine": n + 30}}
	}
	got, crosses := d.restore(Request{Epoch: n + 290, Available: true, Trains: []Train{b}})
	if len(got) != 2 || crosses[a.ID]["serpentine"] != n+390 {
		t.Fatal("completed projections hid an isolated, still-approaching train")
	}
}

func TestDropoutFiveMinuteGuardrails(t *testing.T) {
	for name, modify := range map[string]func(*Request, *dropoutState, Train, int64){
		"cancellation": func(q *Request, d *dropoutState, a Train, n int64) { q.Cancelled = []string{a.ID} },
		"broad loss": func(q *Request, d *dropoutState, a Train, n int64) {
			x := a
			x.ID = "E903|service"
			d.tracks[x.ID] = dropoutTrack{train: x, seen: n, passes: map[string]int64{"serpentine": n + 390}}
		},
		"crossing already cleared": func(q *Request, d *dropoutState, a Train, n int64) {
			x := d.tracks[a.ID]
			x.passes["serpentine"] = n + 250
		},
	} {
		t.Run(name, func(t *testing.T) {
			d, a, b, n := dropoutFixture(t)
			q := Request{Epoch: n + 300, Available: true, Trains: []Train{b}}
			modify(&q, &d, a, n)
			d.cancel(q)
			if got, kept := d.restore(q); len(got) != 1 || len(kept) != 0 {
				t.Fatal("late dropout bypassed a guardrail")
			}
		})
	}
}

func TestDropoutRemembersAlreadySupportedFutureCrossing(t *testing.T) {
	d, a, b, n := dropoutFixture(t)
	input := map[string]map[Key]float64{a.ID: {{Code: "PERSE", Event: "D"}: float64(n - 30)}}
	d.observe(n, 0, []Train{a, b}, Result{Windows: map[string][]Window{
		"serpentine": {{Start: n + 605, End: n + 777, Members: []Member{{ID: a.ID, ETA: n + 750}}}},
		"sandymount": {{Start: n + 761, End: n + 938, Members: []Member{{ID: a.ID, ETA: n + 915}}}},
		"merrion":    {{Start: n + 670, End: n + 820, Unavailable: true, Members: []Member{{ID: a.ID, ETA: n + 800}}}},
	}}, input)
	_, keep := d.restore(Request{Epoch: n + 300, Available: true, Trains: []Train{b}})
	if len(keep[a.ID]) != 1 || keep[a.ID]["serpentine"] != n+750 {
		t.Fatal("only the already supported crossing inside the admission horizon should be retained")
	}
}
