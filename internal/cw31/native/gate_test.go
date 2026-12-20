package native

import (
	"math"
	"math/rand"
	"os"
	"sort"
	"strconv"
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
		in.Forecasts[id] = map[Key]Estimate{{Code: "cx", Event: "lansdowne"}: {at, at - 5, at + 5, 10}}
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
	st := map[Key]float64{{Code: "SIDNY", Event: "D"}: now - 60, {Code: "SMONT", Event: "D"}: now + 20, {Code: "SMONT", Event: "A"}: now}
	got, ok := VisiblePassage("N", "sandymount", st)
	want := float64(now-60) + 60*((CX["sandymount"]-ST["SIDNY"])/(ST["SMONT"]-ST["SIDNY"]))
	if !ok || math.Abs(got-want) > 1e-6 {
		t.Fatalf("got %v/%v want %v", got, ok, want)
	}
	delete(st, Key{Code: "SIDNY", Event: "D"})
	if _, ok := VisiblePassage("N", "sandymount", st); ok {
		t.Fatal("unbracketed stamp cannot establish passage")
	}
	st[Key{Code: "SIDNY", Event: "A"}] = now - 70
	delete(st, Key{Code: "SMONT", Event: "A"})
	got, ok = VisiblePassage("N", "sandymount", st)
	want = float64(now+20-30) - (1-(CX["sandymount"]-ST["SIDNY"])/(ST["SMONT"]-ST["SIDNY"]))*90
	if !ok || math.Abs(got-want) > 1e-6 {
		t.Fatalf("fallback got %v/%v want %v", got, ok, want)
	}

	in := GateInput{
		Issue: now, Theta: .6, Directions: map[string]string{"E1": "S", "E2": "S"},
		Forecasts: map[string]map[Key]Estimate{
			"E1": {{Code: "cx", Event: "lansdowne"}: {now + 30, now + 25, now + 35, 10}},
			"E2": {{Code: "cx", Event: "lansdowne"}: {now + 60, now + 55, now + 65, 10}},
		},
		Stamps: map[string]map[Key]float64{"E2": {{Code: "GCDK", Event: "A"}: now - 10}},
	}
	w, h := GateForecast(in)
	if len(w["lansdowne"]) != 1 || !w["lansdowne"][0].Unsupported || len(h["lansdowne"]) != 0 {
		t.Fatalf("locked follower should remain in an unavailable span: %v, %v", w, h)
	}
}

func TestGateObservedTriggerPull(t *testing.T) {
	const now = 1800000000
	in := GateInput{Issue: now, Theta: .6, Directions: map[string]string{"X": "N"}, Forecasts: map[string]map[Key]Estimate{"X": {
		{Code: "cx", Event: "merrion"}:    {now - 200, now - 205, now - 195, 5},
		{Code: "cx", Event: "sydney"}:     {now - 100, now - 105, now - 95, 5},
		{Code: "cx", Event: "sandymount"}: {now + 98, now + 93, now + 103, 5},
		{Code: "cx", Event: "serpentine"}: {now + 80, now + 75, now + 85, 5},
		{Code: "cx", Event: "lansdowne"}:  {now + 130, now + 125, now + 135, 5},
	}}, Stamps: map[string]map[Key]float64{"X": {{Code: "SIDNY", Event: "D"}: now - 20}}}
	w, h := GateForecast(in)
	actual := h["sandymount"]["X"]
	if math.Abs(actual-(float64(now+80)-gateTravel("sandymount", "serpentine"))) > 1e-6 {
		t.Fatalf("incorrect pull: %v", h)
	}
	if _, changed := h["serpentine"]["X"]; changed || w["serpentine"][0].Start != now+5 {
		t.Fatalf("pulled the anchor: %v / %v", w, h)
	}
	in.Forecasts["X"][Key{Code: "cx", Event: "serpentine"}] = Estimate{now - 50, now - 55, now - 45, 5}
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
					in.Forecasts[id][Key{Code: "cx", Event: cx}] = Estimate{a, a - 5, a + 5, 5}
				}
			}
		}
		w, h := GateForecast(in)
		eta := func(cx, id string) float64 {
			if v, ok := h[cx][id]; ok {
				return v
			}
			return in.Forecasts[id][Key{Code: "cx", Event: cx}][0]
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

// CW-07: an observed trigger fixes the closing. Refreshing the passage forecast,
// including to inside gateMinLead of that closing, moves the published passage and
// never the closing; later crossings stay in route order.
func TestGateObservedClosingDoesNotFollowPassageForecast(t *testing.T) {
	const now = 1800000000
	closing := float64(now-15) + crossingGateParams("serpentine", nil).triggerN
	for _, d := range []float64{0, -25, -60, 30, 200} {
		in := GateInput{Issue: now, Theta: .6, Directions: map[string]string{"X": "N"}, Forecasts: map[string]map[Key]Estimate{"X": {}},
			Stamps: map[string]map[Key]float64{"X": {{Code: "SIDNY", Event: "D"}: now - 15}}}
		for cx, off := range map[string]float64{"merrion": -150, "sydney": -90, "sandymount": 0, "serpentine": 60, "lansdowne": 120} {
			a := now + off + d
			in.Forecasts["X"][Key{Code: "cx", Event: cx}] = Estimate{a, a - 5, a + 5, 5}
		}
		w, h := GateForecast(in)
		eta := func(cx string) float64 {
			if v, ok := h[cx]["X"]; ok {
				return v
			}
			return in.Forecasts["X"][Key{Code: "cx", Event: cx}][0]
		}
		ws := w["serpentine"]
		if len(ws) != 1 || ws[0].Unsupported || ws[0].Start != closing {
			t.Fatalf("shift %v: closing moved: %+v want start %v", d, ws, closing)
		}
		if eta("serpentine") < closing+gateMinLead-1e-6 || eta("serpentine") >= ws[0].End {
			t.Fatalf("shift %v: passage %v not after closing+%v inside %+v", d, eta("serpentine"), gateMinLead, ws[0])
		}
		if eta("lansdowne") < eta("serpentine")+gateTravel("serpentine", "lansdowne")-1e-6 {
			t.Fatalf("shift %v: route order broken: %v", d, h)
		}
	}
}

// CW-07: a passage pushed later by an observed trigger stays as late at every later
// crossing (the forecast spacing between crossings is kept).
func TestGateObservedTriggerPushCarriedDownstream(t *testing.T) {
	const now = 1800000000
	off := map[string]float64{"lansdowne": 40, "serpentine": 20, "sandymount": 140, "sydney": 230, "merrion": 320}
	in := GateInput{Issue: now, Theta: .6, Directions: map[string]string{"X": "S"}, Forecasts: map[string]map[Key]Estimate{"X": {}},
		Stamps: map[string]map[Key]float64{"X": {{Code: "GCDK", Event: "A"}: now - 40, {Code: "GCDK", Event: "D"}: now - 10}}}
	for cx, o := range off {
		a := now + o
		in.Forecasts["X"][Key{Code: "cx", Event: cx}] = Estimate{a, a - 5, a + 5, 5}
	}
	w, h := GateForecast(in)
	eta := func(cx string) float64 {
		if v, ok := h[cx]["X"]; ok {
			return v
		}
		return now + off[cx]
	}
	closing := float64(now-10) + crossingGateParams("serpentine", nil).triggerS
	if s := w["serpentine"][0]; s.Unsupported || s.Start != closing {
		t.Fatalf("serpentine closing %+v, want start %v", s, closing)
	}
	push := eta("serpentine") - (now + off["serpentine"])
	if eta("serpentine") < closing+gateMinLead-1e-6 || push <= 0 {
		t.Fatalf("serpentine passage %v not pushed after closing %v", eta("serpentine"), closing)
	}
	route := gateRoute("S")
	for i := 2; i < len(route); i++ {
		if eta(route[i])-eta(route[i-1]) < off[route[i]]-off[route[i-1]]-1e-6 {
			t.Fatalf("delay not carried from %s to %s: %v", route[i-1], route[i], h)
		}
	}
}

func heldCycleCase(partnerAmber float64) ([]GateWindow, map[string]float64) {
	in := []gateCandidate{
		{id: "a", amber: 0, clear: 140, passage: 140, sigma: 5, direction: "S"},
		{id: "c", amber: 45, clear: 180, passage: 180, sigma: 5, direction: "S"},
		{id: "b", amber: partnerAmber, clear: 260, passage: 260, sigma: 5, direction: "N"},
	}
	return fitGateCycles(in, crossingGateParams("test", nil), .6, map[string]bool{"b": true}, true)
}

// CW-03/CW-05: c is held behind a's closure (queued amber 195). The confirmed
// opposing train b was observed to close the barrier at 188: the cycle starts there
// (a 23 s opening), never after the observed closing.
func TestGateConfirmedPartnerBeforeHeldCycleStartsIt(t *testing.T) {
	out, held := heldCycleCase(188)
	if len(out) != 2 || out[1].Unsupported || out[1].Start != 188 || len(out[1].IDs) != 2 {
		t.Fatalf("want held cycle starting at the observed closing, got %+v", out)
	}
	if out[1].Start-out[0].End < gateMinOpen {
		t.Fatalf("opening under %v s: %+v", gateMinOpen, out)
	}
	if _, ok := held["b"]; ok {
		t.Fatalf("confirmed train was held: %v", held)
	}
}

// CW-03/CW-05: b's observed closing (175) falls inside the 20 s opening after a's
// closure. No window may open across it: b joins a's closure as one unavailable span
// and c queues behind that span.
func TestGateConfirmedPartnerInsideOpeningNeverShownOpen(t *testing.T) {
	out, held := heldCycleCase(175)
	seen := map[string]bool{}
	for i, w := range out {
		for _, id := range w.IDs {
			seen[id] = true
			if id == "b" && w.Start > 175 {
				t.Fatalf("observed closing shown open: %+v", out)
			}
			if h, ok := held[id]; ok && !w.Unsupported && (h < w.Start+50 || h >= w.End) {
				t.Fatalf("held passage outside its cycle: %+v / %v", out, held)
			}
		}
		if i > 0 && w.Start-out[i-1].End < gateMinOpen {
			t.Fatalf("opening under %v s: %+v", gateMinOpen, out)
		}
	}
	if len(seen) != 3 || held["b"] != 0 {
		t.Fatalf("lost a train or held the confirmed one: %+v / %v", out, held)
	}
}

// gateForecastTier is GateForecast with the tier that produced the result.
func gateForecastTier(in GateInput) (map[string][]GateWindow, gateTimes, string, preparedGate) {
	p := prepareGate(in)
	for _, tier := range []string{"holds", "no-holds"} {
		if w, h, ok := p.settle(tier == "holds"); ok {
			return w, h, tier, p
		}
	}
	w := make(map[string][]GateWindow, len(CrossingOrder))
	for _, cx := range CrossingOrder {
		w[cx], _ = p.crossing(cx, nil, false)
	}
	return w, newGateTimes(), "raw", p
}

type gateStressCase struct {
	in      GateInput
	passage map[string]map[string]float64 // undelayed model passage by train and crossing
}

func gateStressScenario(r *rand.Rand, spacing string, chaos, conflict bool) gateStressCase {
	const now = 1800000000
	off := map[string]float64{"lansdowne": 0, "serpentine": 45, "sandymount": 100, "sydney": 200, "merrion": 290}
	gap := map[string][2]float64{"normal": {240, 480}, "tight": {140, 120}, "extreme": {90, 70}}[spacing]
	noise := 8.0
	if chaos {
		noise = 40
	}
	c := gateStressCase{in: GateInput{Issue: now, Theta: .6, Directions: map[string]string{}, Forecasts: map[string]map[Key]Estimate{},
		Stamps: map[string]map[Key]float64{}}, passage: map[string]map[string]float64{}}
	rear := map[string]float64{}
	c.in.PredictEvent = func(id string, _ Key) (float64, bool) { v, ok := rear[id]; return v, ok }
	for _, dn := range []string{"S", "N"} {
		k := 0
		for x := r.Float64()*400 - 200; x < 1800; x += gap[0] + r.Float64()*gap[1] {
			prefix := "E"
			if chaos && dn == "S" && r.Float64() < .15 {
				prefix = "A" // long train: clears Lansdowne after its rear reaches the station
			}
			id := prefix + dn + string(rune('a'+k))
			k++
			ps := map[string]float64{}
			for _, cx := range CrossingOrder {
				o := off[cx]
				if dn == "N" {
					o = 290 - o
				}
				ps[cx] = x + o + (r.Float64()*2-1)*noise
			}
			route := gateRoute(dn)
			if conflict {
				i := r.Intn(len(route) - 1)
				ps[route[i+1]] = ps[route[i]] - r.Float64()*60 // reversed model forecast
			}
			c.in.Directions[id] = dn
			if chaos && r.Float64() < .08 {
				c.in.Directions[id] = "" // unknown direction
			}
			c.in.Forecasts[id], c.in.Stamps[id], c.passage[id] = map[Key]Estimate{}, map[Key]float64{}, map[string]float64{}
			for cx, p := range ps {
				c.in.Forecasts[id][Key{Code: "cx", Event: cx}] = Estimate{now + p, now + p - 10, now + p + 10, 5}
				c.passage[id][cx] = now + p
			}
			if prefix == "A" {
				rear[id] = now + ps["lansdowne"] + 10
			}
			for _, cx := range []string{"lansdowne", "serpentine"} {
				key, ok := gateTrigger(cx, dn)
				if !ok {
					continue
				}
				lead := 40 + r.Float64()*160 // trigger event before passage, both sides of gateMinLead
				if r.Float64() < .05 {
					lead = 450 + r.Float64()*450 // suspect trigger, more than gateMaxLead early
				}
				ev := ps[cx] - lead
				if ev < -5 && (ps[cx] > -30 || conflict) {
					c.in.Stamps[id][key] = now + ev
				} else {
					c.in.Forecasts[id][key] = Estimate{now + ev, now + ev - 10, now + ev + 10, 5}
				}
			}
		}
	}
	return c
}

// gateStressViolations checks one forecast against the CW-02/03/05/07/08 rules and
// the observed-trigger rules. Returns violation counts by name and the tier used.
func gateStressViolations(c gateStressCase) (map[string]int, string, map[string][]GateWindow, preparedGate) {
	in := c.in
	w, h, tier, p := gateForecastTier(in)
	bad := map[string]int{}
	eta := func(cx, id string) float64 {
		if v, ok := h[cx][id]; ok {
			return v
		}
		return p.base[cx][id]
	}
	for _, cx := range CrossingOrder {
		seen := map[string]bool{}
		for i, x := range w[cx] {
			if i > 0 && x.Start-w[cx][i-1].End < gateMinOpen-1e-6 || x.Start >= x.End {
				bad["contract"]++
			}
			if x.Unsupported && len(x.IDs) < 2 || !x.Unsupported && (len(x.IDs) > 2 || len(x.IDs) == 2 &&
				!(validGateDirection(in.Directions[x.IDs[0]]) && validGateDirection(in.Directions[x.IDs[1]]) && in.Directions[x.IDs[0]] != in.Directions[x.IDs[1]])) {
				bad["contract"]++
			}
			for _, id := range x.IDs {
				if seen[id] {
					bad["contract"]++
				}
				seen[id] = true
				if !x.Unsupported && (eta(cx, id) < x.Start || eta(cx, id) >= x.End) {
					bad["eta_outside"]++
				}
			}
		}
		if len(seen) != len(p.base[cx]) {
			bad["lost_train"]++
		}
	}
	if tier == "raw" {
		return bad, tier, w, p // the v1.0.9 last resort publishes unresolved model times
	}
	for id, dn := range in.Directions {
		route := gateRoute(dn)
		needsFix := false
		for i := 1; i < len(route); i++ {
			a, b := route[i-1], route[i]
			if c.passage[id][b]-c.passage[id][a] < gateTravel(a, b) {
				needsFix = true
			}
		}
		for i := 1; i < len(route); i++ {
			a, b := route[i-1], route[i]
			_, okA := p.base[a][id]
			_, okB := p.base[b][id]
			if !okA || !okB {
				continue
			}
			if p.seen[a][id] && p.seen[b][id] {
				continue // two observed passages are evidence, not a forecast
			}
			if eta(b, id)-eta(a, id) < gateTravel(a, b)-1e-6 {
				bad["route_order"]++
			} else if !needsFix && eta(b, id)-eta(a, id) < p.base[b][id]-p.base[a][id]-1e-6 {
				bad["delay_not_carried"]++
			}
		}
	}
	for _, cx := range CrossingOrder {
		for _, dn := range []string{"N", "S"} {
			var ids []string
			for id := range p.base[cx] {
				if in.Directions[id] == dn {
					ids = append(ids, id)
				}
			}
			sort.Slice(ids, func(i, j int) bool { return p.base[cx][ids[i]] < p.base[cx][ids[j]] })
			for i := 1; i < len(ids); i++ {
				b0, b1 := p.base[cx][ids[i-1]], p.base[cx][ids[i]]
				if p.seen[cx][ids[i-1]] && p.seen[cx][ids[i]] || b0 == b1 {
					continue // both passages observed, or tied forecasts (no defined order)
				}
				if eta(cx, ids[i]) < eta(cx, ids[i-1]) {
					bad["overtake"]++
				} else if eta(cx, ids[i])-eta(cx, ids[i-1]) < math.Min(gateMinHeadway, b1-b0)-1e-6 {
					bad["headway"]++
				}
			}
		}
		for id, base := range p.base[cx] {
			if base >= in.Issue && eta(cx, id) < in.Issue {
				bad["vanished"]++
			}
			event, ok := p.knownTrigger[cx][id]
			if !ok || p.seen[cx][id] {
				continue
			}
			closing := event + triggerOffsetForTest(in.Directions[id], p.params[cx])
			if closing < base-gateMaxLead {
				continue // suspect trigger: the closing follows the passage
			}
			if eta(cx, id) < closing+gateMinLead-1e-6 {
				bad["passage_before_observed_closing"]++
			}
			for _, x := range w[cx] {
				if x.Unsupported || !containsID(x.IDs, id) {
					continue
				}
				if x.Start > closing+1e-6 {
					bad["open_after_observed_closing"]++
				}
				if x.IDs[0] == id && math.Abs(x.Start-closing) > 1e-6 {
					bad["observed_closing_moved"]++
				}
			}
		}
	}
	return bad, tier, w, p
}

func triggerOffsetForTest(direction string, p gateParams) float64 {
	if direction == "N" {
		return p.triggerN
	}
	return p.triggerS
}

func containsID(ids []string, id string) bool {
	for _, x := range ids {
		if x == id {
			return true
		}
	}
	return false
}

// Property test over random schedules: normal, tight and extreme spacing, chaos (noise,
// unknown directions, long trains), reversed model forecasts, observed and suspect
// triggers. Each case is also re-forecast after refreshing some model passages: an
// observed closing must not move (CW-07). CW_GATE_STRESS_N sets cases per mode.
func TestGateRandomSchedulesKeepRulesAndEvidence(t *testing.T) {
	n := 60
	if v, err := strconv.Atoi(os.Getenv("CW_GATE_STRESS_N")); err == nil && v > 0 {
		n = v
	}
	for _, spacing := range []string{"normal", "tight", "extreme"} {
		for _, mode := range []string{"plain", "chaos", "conflict"} {
			r := rand.New(rand.NewSource(int64(len(spacing)*31 + len(mode))))
			total, tiers, checked := map[string]int{}, map[string]int{}, 0
			for q := 0; q < n; q++ {
				c := gateStressScenario(r, spacing, mode == "chaos", mode == "conflict")
				bad, tier, w1, p1 := gateStressViolations(c)
				tiers[tier]++
				for k, v := range bad {
					total[k] += v
				}
				// refresh: move some model passages, keep every observed event
				var ids []string
				for id := range c.in.Directions {
					ids = append(ids, id)
				}
				sort.Strings(ids)
				moved := map[string]bool{ids[r.Intn(len(ids))]: true}
				for _, cx := range CrossingOrder {
					for _, id := range orderedKeys(p1.knownTrigger[cx]) {
						if r.Float64() < .5 {
							moved[id] = true
						}
					}
				}
				c2 := gateStressCase{in: c.in, passage: map[string]map[string]float64{}}
				c2.in.Forecasts = map[string]map[Key]Estimate{}
				for _, id := range orderedKeys(c.in.Forecasts) {
					f := c.in.Forecasts[id]
					d := 0.0
					if moved[id] {
						d = (r.Float64()*2 - 1) * 90
					}
					c2.in.Forecasts[id], c2.passage[id] = map[Key]Estimate{}, map[string]float64{}
					for k, e := range f {
						if k.Code == "cx" {
							e = Estimate{e[0] + d, e[1] + d, e[2] + d, e[3]}
							c2.passage[id][k.Event] = e[0]
						}
						c2.in.Forecasts[id][k] = e
					}
				}
				bad2, tier2, w2, p2 := gateStressViolations(c2)
				tiers[tier2]++
				for k, v := range bad2 {
					total[k] += v
				}
				if tier == "raw" || tier2 == "raw" {
					continue
				}
				for _, cx := range CrossingOrder {
					for id, event := range p1.knownTrigger[cx] {
						b1, ok1 := p1.base[cx][id]
						b2, ok2 := p2.base[cx][id]
						if !ok1 || !ok2 || p1.seen[cx][id] {
							continue
						}
						closing := event + triggerOffsetForTest(c.in.Directions[id], p1.params[cx])
						if closing < b1-gateMaxLead || closing < b2-gateMaxLead {
							continue
						}
						s1, lead1 := leadStart(w1[cx], id)
						s2, lead2 := leadStart(w2[cx], id)
						if lead1 && lead2 {
							checked++
							if math.Abs(s1-s2) > 1e-6 {
								total["closing_follows_refresh"]++
							}
						}
					}
				}
			}
			t.Logf("%s/%s: %d cases x2, tiers %v, refresh pairs %d, violations %v", spacing, mode, n, tiers, checked, total)
			for k, v := range total {
				if v > 0 {
					t.Errorf("%s/%s: %s = %d", spacing, mode, k, v)
				}
			}
		}
	}
}

func leadStart(ws []GateWindow, id string) (float64, bool) {
	for _, x := range ws {
		if !x.Unsupported && len(x.IDs) > 0 && x.IDs[0] == id {
			return x.Start, true
		}
	}
	return 0, false
}

// CW-05/CW-07: X's observed trigger pushes its Serpentine passage later; Y, 70 s behind
// with its own observed trigger, keeps the forecast spacing by moving its passage, not
// its closing. The forecast settles instead of falling back to unresolved model times.
func TestGateObservedTriggerFollowerKeepsSpacing(t *testing.T) {
	const now = 1800000000
	in := GateInput{Issue: now, Theta: .6, Directions: map[string]string{"X": "S", "Y": "S"},
		Forecasts: map[string]map[Key]Estimate{
			"X": {{Code: "cx", Event: "serpentine"}: {now + 20, now + 15, now + 25, 5}},
			"Y": {{Code: "cx", Event: "serpentine"}: {now + 90, now + 85, now + 95, 5}},
		},
		Stamps: map[string]map[Key]float64{"X": {{Code: "GCDK", Event: "D"}: now - 10}, "Y": {{Code: "GCDK", Event: "D"}: now - 5}}}
	w, h := GateForecast(in)
	x, y := h["serpentine"]["X"], h["serpentine"]["Y"]
	off := crossingGateParams("serpentine", nil).triggerS
	if x < now-10+off+gateMinLead-1e-6 || y < now-5+off+gateMinLead-1e-6 {
		t.Fatalf("passages not after their observed closings: %v", h)
	}
	if y-x < 70-1e-6 {
		t.Fatalf("follower spacing lost: X %v Y %v", x, y)
	}
	for _, id := range []string{"X", "Y"} {
		closing := map[string]float64{"X": now - 10 + off, "Y": now - 5 + off}[id]
		found := false
		for _, g := range w["serpentine"] {
			if containsID(g.IDs, id) {
				found = true
				if g.Start > closing+1e-6 {
					t.Fatalf("%s observed closing shown open: %+v", id, w["serpentine"])
				}
			}
		}
		if !found {
			t.Fatalf("lost %s: %+v", id, w["serpentine"])
		}
	}
}
