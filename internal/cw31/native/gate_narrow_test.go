package native

import "testing"

// A train held upstream has a wide spread, so an opposing train whose estimated first amber
// comes before its estimated fully-open can narrowly fail the spread check. When the opposing
// train is timed within the narrow-miss limit, the estimates give the road no opening, so the
// forecast is one continuous closure, not a reopening manufactured by holding the second train
// at its signal (CW-02, CW-03, CW-05).
func TestGateNarrowOpposingMissKeepsOneClosure(t *testing.T) {
	p := crossingGateParams("sydney", nil)
	first := gateCandidate{id: "held", direction: "N", amber: 100, clear: 265, passage: 265, sigma: 60}
	next := gateCandidate{id: "next", direction: "S", amber: 279, clear: 424, passage: 424, sigma: 20}
	end := first.clear + p.release
	if next.amber > end {
		t.Fatalf("fixture: second amber %v must not follow the first fully-open %v", next.amber, end)
	}
	// The opposing train's spread up to and including the narrow-miss limit.
	for _, sigma := range []float64{next.sigma, gateNarrowSpread} {
		next.sigma = sigma
		for _, allowHold := range []bool{true, false} {
			rows, holds := fitGateCycles([]gateCandidate{first, next}, p, 0.6, map[string]bool{}, allowHold)
			if len(rows) != 1 || rows[0].Unsupported || len(rows[0].IDs) != 2 || len(holds) != 0 {
				t.Fatalf("sigma=%v allowHold=%v: want one supported two-train closure and no hold, got rows=%+v holds=%v", sigma, allowHold, rows, holds)
			}
			if rows[0].Start != first.amber || rows[0].End != next.clear+p.release {
				t.Fatalf("sigma=%v allowHold=%v: boundaries moved: %+v", sigma, allowHold, rows[0])
			}
		}
	}
}

func TestGateNarrowOpposingMissControls(t *testing.T) {
	p := crossingGateParams("sydney", nil)
	base := func() (gateCandidate, gateCandidate) {
		return gateCandidate{id: "held", direction: "N", amber: 100, clear: 265, passage: 265, sigma: 60},
			gateCandidate{id: "next", direction: "S", amber: 279, clear: 424, passage: 424, sigma: 20}
	}
	t.Run("amber after the fully-open is still a queued reopening", func(t *testing.T) {
		a, b := base()
		b.amber = a.clear + p.release + 5
		rows, holds := fitGateCycles([]gateCandidate{a, b}, p, 0.6, map[string]bool{}, true)
		if len(rows) != 2 || rows[1].Start != rows[0].End+p.reopen || len(holds) != 0 {
			t.Fatalf("want the queued follower after a %v s opening, got rows=%+v holds=%v", p.reopen, rows, holds)
		}
	})
	t.Run("two wide spreads keep the queued reopening", func(t *testing.T) {
		a, b := base()
		b.sigma = gateNarrowSpread + 1 // neither passage is timed within the narrow-miss limit
		rows, _ := fitGateCycles([]gateCandidate{a, b}, p, 0.6, map[string]bool{}, true)
		if len(rows) != 2 || rows[0].Unsupported || rows[1].Unsupported || rows[1].Start != rows[0].End+p.reopen {
			t.Fatalf("want the queued follower after a %v s opening, got %+v", p.reopen, rows)
		}
		rows, _ = fitGateCycles([]gateCandidate{a, b}, p, 0.6, map[string]bool{}, false)
		for _, w := range rows {
			if !w.Unsupported && len(w.IDs) == 2 {
				t.Fatalf("without holds a wide-spread miss must not become a supported closure, got %+v", rows)
			}
		}
	})
	t.Run("same direction never joins", func(t *testing.T) {
		a, b := base()
		b.direction = "N"
		rows, _ := fitGateCycles([]gateCandidate{a, b}, p, 0.6, map[string]bool{}, true)
		if len(rows) != 2 || rows[1].Start-rows[0].End < gateMinOpen {
			t.Fatalf("same-direction pair joined: %+v", rows)
		}
	})
	t.Run("observed closing keeps the confirmed-overlap rule", func(t *testing.T) {
		a, b := base()
		rows, _ := fitGateCycles([]gateCandidate{a, b}, p, 0.6, map[string]bool{"held": true, "next": true}, true)
		if len(rows) != 1 || !rows[0].Unsupported {
			t.Fatalf("an unconfirmed observed overlap must stay unavailable: %+v", rows)
		}
	})
	t.Run("a long first hold fails the duration check", func(t *testing.T) {
		a, b := base()
		a.amber = a.clear - p.maxHold
		rows, _ := fitGateCycles([]gateCandidate{a, b}, p, 0.6, map[string]bool{}, true)
		if len(rows) != 2 || rows[1].Start-rows[0].End < gateMinOpen {
			t.Fatalf("joined past the hold-duration check: %+v", rows)
		}
	})
	t.Run("an intervening train is not jumped", func(t *testing.T) {
		a, b := base()
		x := gateCandidate{id: "between", direction: "N", amber: 200, clear: 390, passage: 390, sigma: 20}
		rows, _ := fitGateCycles([]gateCandidate{a, x, b}, p, 0.6, map[string]bool{}, true)
		for _, w := range rows {
			if len(w.IDs) == 2 && w.IDs[0] == "held" && w.IDs[1] == "next" {
				t.Fatalf("joined across an intervening train: %+v", rows)
			}
		}
	})
	t.Run("a second amber one second before the fully-open is one closure", func(t *testing.T) {
		a, b := base()
		a.sigma, b.sigma = 5, 5
		b.amber = a.clear + p.release - 1 // overlaps by less than the gap allowance
		rows, holds := fitGateCycles([]gateCandidate{a, b}, p, 0.6, map[string]bool{}, true)
		if len(rows) != 1 || len(rows[0].IDs) != 2 || len(holds) != 0 {
			t.Fatalf("want one closure: the amber precedes the fully-open, got rows=%+v holds=%v", rows, holds)
		}
	})
}

// A new narrow join by less than the usual change between two refreshes waits for one confirming
// refresh when the previous refresh kept the pair apart; a join that is already shown, a clear
// margin and a pair the rule has not evaluated before join at once. Nothing makes a closure that

// Three alternating trains (synthetic relative seconds, not observations). The first train's spread is
// wide, so the second narrowly misses the ordinary join with it; the second and third overlap well.
func competingTriple(first, second string) (gateCandidate, gateCandidate, gateCandidate) {
	return gateCandidate{id: "a", direction: first, amber: 100, clear: 265, passage: 265, sigma: 60},
		gateCandidate{id: "b", direction: second, amber: 279, clear: 424, passage: 424, sigma: 20},
		gateCandidate{id: "c", direction: first, amber: 340, clear: 485, passage: 485, sigma: 20}
}

func ids(rows []GateWindow) [][]string {
	out := make([][]string, len(rows))
	for i, w := range rows {
		out[i] = w.IDs
	}
	return out
}

// Before the first closing begins, the narrow exception does not take a follower that would pair with
// the next opposing train under the ordinary rules: greedy A+B would leave C to queue on its own behind
// a long hold, although B+C is the stronger ordinary pairing (CW-02, CW-03, CW-05).
func TestThreeTrainCompetingPairs(t *testing.T) {
	p := crossingGateParams("sydney", nil)
	a := gateCandidate{id: "a", direction: "N", amber: 100, clear: 265, passage: 265, sigma: 60}
	b := gateCandidate{id: "b", direction: "S", amber: 279, clear: 424, passage: 424, sigma: 20}
	c := gateCandidate{id: "c", direction: "N", amber: 340, clear: 485, passage: 485, sigma: 20}
	w, _ := fitGateCycles([]gateCandidate{a, b, c}, p, .6, map[string]bool{}, true)
	if len(w) != 2 || w[0].Unsupported || w[1].Unsupported ||
		len(w[0].IDs) != 1 || len(w[1].IDs) != 2 ||
		w[0].IDs[0] != "a" || w[1].IDs[0] != "b" || w[1].IDs[1] != "c" {
		t.Fatalf("ordinary B+C pairing was displaced: %+v", w)
	}
}

func TestGateNarrowCompetingPairControls(t *testing.T) {
	p := crossingGateParams("sydney", nil)
	pairBC := func(rows []GateWindow) bool {
		return len(rows) == 2 && !rows[0].Unsupported && !rows[1].Unsupported && len(rows[0].IDs) == 1 &&
			len(rows[1].IDs) == 2 && rows[1].IDs[0] == "b" && rows[1].IDs[1] == "c"
	}
	pairAB := func(rows []GateWindow) bool {
		return len(rows) == 2 && !rows[0].Unsupported && len(rows[0].IDs) == 2 && rows[0].IDs[0] == "a" && rows[0].IDs[1] == "b"
	}
	t.Run("both directions", func(t *testing.T) {
		for _, d := range [][2]string{{"N", "S"}, {"S", "N"}} {
			a, b, c := competingTriple(d[0], d[1])
			if rows, _ := fitGateCycles([]gateCandidate{a, b, c}, p, .6, map[string]bool{}, true); !pairBC(rows) {
				t.Fatalf("%s/%s/%s: want A then B+C, got %v", d[0], d[1], d[0], ids(rows))
			}
		}
	})
	t.Run("no competing train keeps the narrow join", func(t *testing.T) {
		a, b, c := competingTriple("N", "S")
		c.amber, c.clear, c.passage = 900, 1040, 1040 // far behind: B and C cannot pair
		if rows, _ := fitGateCycles([]gateCandidate{a, b, c}, p, .6, map[string]bool{}, true); !pairAB(rows) {
			t.Fatalf("want A+B then C, got %v", ids(rows))
		}
	})
	t.Run("a third train in the same direction as the follower is not a competitor", func(t *testing.T) {
		a, b, c := competingTriple("N", "S")
		c.direction = "S"
		if rows, _ := fitGateCycles([]gateCandidate{a, b, c}, p, .6, map[string]bool{}, true); !pairAB(rows) {
			t.Fatalf("want A+B then C, got %v", ids(rows))
		}
	})
	t.Run("tied ambers keep the ordinary pairing", func(t *testing.T) {
		a, b, c := competingTriple("N", "S")
		b.amber = a.clear + p.release // exactly at the first fully-open: still a narrow miss
		c.amber = b.amber             // the competitor's amber ties the follower's
		if rows, _ := fitGateCycles([]gateCandidate{a, b, c}, p, .6, map[string]bool{}, true); !pairBC(rows) {
			t.Fatalf("want A then B+C, got %v", ids(rows))
		}
	})
	t.Run("an observed closing in the third train supports the competing pair", func(t *testing.T) {
		a, b, c := competingTriple("N", "S")
		c.sigma, c.observedTriggerAmber = 200, true // too uncertain for the ordinary join, but observed
		c.amber, c.clear, c.passage = 380, 520, 520
		rows, _ := fitGateCycles([]gateCandidate{a, b, c}, p, .6, map[string]bool{"c": true}, true)
		if !pairBC(rows) {
			t.Fatalf("want A then B+C on the observed overlap, got %v", ids(rows))
		}
	})
	t.Run("an observed third train that cannot share the queued cycle does not compete", func(t *testing.T) {
		a, b, c := competingTriple("N", "S")
		c.observedTriggerAmber = true
		c.amber, c.clear, c.passage = 330, 345, 345 // would have to pass less than reclose_lead after B's queued amber
		rows, _ := fitGateCycles([]gateCandidate{a, b, c}, p, .6, map[string]bool{"c": true}, true)
		for _, w := range rows {
			if !w.Unsupported && len(w.IDs) == 2 && w.IDs[0] == "b" && w.IDs[1] == "c" {
				t.Fatalf("an observed train was held to form the competing pair: %v", ids(rows))
			}
		}
	})
	t.Run("once the first closing has begun the narrow join stands", func(t *testing.T) {
		a, b, c := competingTriple("N", "S")
		stock := map[gateJoinPair]narrowDecision{}
		prior := map[gateJoinPair]narrowDecision{{"a", "b"}: narrowJoin}
		rows, _ := fitGateCyclesNarrow([]gateCandidate{a, b, c}, p, .6, map[string]bool{}, true,
			&narrowState{issue: a.amber + 30, prior: prior, stock: stock})
		if !pairAB(rows) || stock[gateJoinPair{"a", "b"}] != narrowJoin {
			t.Fatalf("want A+B then C while the first closure is in progress, got %v (stock %v)", ids(rows), stock)
		}
		rows, _ = fitGateCyclesNarrow([]gateCandidate{a, b, c}, p, .6, map[string]bool{}, true,
			&narrowState{issue: a.amber - 30, prior: prior, stock: map[gateJoinPair]narrowDecision{}})
		if !pairBC(rows) {
			t.Fatalf("before the first closing begins the ordinary pairing wins, got %v", ids(rows))
		}
	})
	t.Run("without holds there is no queued pairing to protect", func(t *testing.T) {
		a, b, c := competingTriple("N", "S")
		rows, _ := fitGateCycles([]gateCandidate{a, b, c}, p, .6, map[string]bool{}, false)
		// A and B share the closure; C cannot be held, so the span is withheld with all three trains.
		if len(rows) != 1 || !rows[0].Unsupported || len(rows[0].IDs) != 3 || rows[0].IDs[0] != "a" || rows[0].IDs[1] != "b" {
			t.Fatalf("want one withheld span starting with the narrow A+B join, got %+v", rows)
		}
	})
}

// A narrow miss is near even odds at any one refresh, so a new join is shown once a second refresh
// repeats it. A closure already shown continues while the first closure is in progress; an ordinary
// join fading into a narrow miss before its first closing begins splits as in the stock fit and stays
// split until that closure is in progress. Nothing keeps a closure joined once the estimates leave a
// real opening (CW-02, CW-03, CW-05).
func TestGateNarrowJoinNeedsConfirmation(t *testing.T) {
	p := crossingGateParams("sydney", nil)
	first := gateCandidate{id: "held", direction: "N", amber: 100, clear: 265, passage: 265, sigma: 60}
	next := gateCandidate{id: "next", direction: "S", amber: 279, clear: 424, passage: 424, sigma: 20}
	pair := gateJoinPair{"held", "next"}
	fit := func(issue float64, prior narrowDecision, b gateCandidate) (bool, narrowDecision) {
		pr := map[gateJoinPair]narrowDecision{}
		if prior != 0 {
			pr[pair] = prior
		}
		stock := map[gateJoinPair]narrowDecision{}
		rows, _ := fitGateCyclesNarrow([]gateCandidate{first, b}, p, .6, map[string]bool{}, true, &narrowState{issue: issue, prior: pr, stock: stock})
		joined := len(rows) == 1 && !rows[0].Unsupported && len(rows[0].IDs) == 2
		if !joined && (len(rows) != 2 || rows[1].Start != rows[0].End+p.reopen) {
			t.Fatalf("a split must keep the queued %v s opening, got %+v", p.reopen, rows)
		}
		return joined, stock[pair]
	}
	ahead, inProgress := first.amber-60, first.amber+60
	for _, c := range []struct {
		name   string
		issue  float64
		prior  narrowDecision
		joined bool
		next   narrowDecision
	}{
		{"new pair: shown at the next refresh", ahead, 0, false, narrowJoin},
		{"kept apart last refresh: shown at the next refresh", ahead, narrowApart, false, narrowJoin},
		{"repeated: shown", ahead, narrowJoin, true, narrowJoin},
		{"repeated while in progress: shown", inProgress, narrowJoin, true, narrowJoin},
		{"ordinary join last refresh, first closure in progress: continues", inProgress, narrowOrdinary, true, narrowJoin},
		{"ordinary join fading before the first closing: split", ahead, narrowOrdinary, false, narrowFaded},
		{"faded: stays split", ahead, narrowFaded, false, narrowFaded},
		{"faded, first closure now in progress: a new join", inProgress, narrowFaded, false, narrowJoin},
	} {
		joined, d := fit(c.issue, c.prior, next)
		if joined != c.joined || d != c.next {
			t.Fatalf("%s: joined=%v decision=%v, want %v %v", c.name, joined, d, c.joined, c.next)
		}
	}
	late := next
	late.amber = first.clear + p.release + 5 // the estimates now leave an opening
	if joined, d := fit(inProgress, narrowJoin, late); joined || d != narrowApart {
		t.Fatalf("a closure the estimates split must not stay joined: joined=%v decision=%v", joined, d)
	}
	ordinary := next
	ordinary.amber = first.amber + 60 // well inside the first closure: the ordinary rule joins
	if joined, d := fit(ahead, narrowFaded, ordinary); !joined || d != narrowOrdinary {
		t.Fatalf("an ordinary join is recorded as such: joined=%v decision=%v", joined, d)
	}
}

// The solver hands the narrow-join decisions of the fit it returns to the next refresh.
func TestGateForecastReturnsNarrowDecisions(t *testing.T) {
	const now = 1800000000
	p := crossingGateParams("sydney", nil)
	a := now + 300.0                // northbound passage, spread 60 s
	b := a + p.release - 5 + p.lead // southbound amber 5 s before the first fully-open, spread 20 s
	in := GateInput{Issue: now, Theta: .6, Directions: map[string]string{"N1": "N", "S1": "S"},
		Forecasts: map[string]map[Key]Estimate{
			"N1": {{Code: "cx", Event: "sydney"}: {a, a - 76.8, a + 76.8}},
			"S1": {{Code: "cx", Event: "sydney"}: {b, b - 25.6, b + 25.6}},
		},
	}
	key := gateJoinPair{"N1", "S1"}
	w, _, stock := gateForecast(in)
	if stock["sydney"][key] != narrowJoin || len(w["sydney"]) != 2 {
		t.Fatalf("a new narrow join waits for the next refresh: windows %+v stock %v", w["sydney"], stock["sydney"])
	}
	in.narrowPrior = stock
	w, _, stock = gateForecast(in)
	if stock["sydney"][key] != narrowJoin || len(w["sydney"]) != 1 || len(w["sydney"][0].IDs) != 2 {
		t.Fatalf("a repeated narrow join is one closure: windows %+v stock %v", w["sydney"], stock["sydney"])
	}
}

// A pair whose join probability sits just under the threshold alternates between one closure and two
// at successive refreshes while neither estimate moves. A pair the previous refresh joined stays one
// closure while its join probability is at least gateKeepTheta, the estimates leave no opening of the
// minimum length, the follower has no observed closing, no other pairing competes for the follower,
// and the first closing is between gateKeepLead and gateKeepMaxLead ahead. Otherwise the stock fit
// decides (CW-02, CW-03, CW-08).
func TestGateKeepsJoinedPair(t *testing.T) {
	p := crossingGateParams("sydney", nil)
	// Both spreads are wider than the narrow-miss limit, so only the keep rule can join them.
	first := gateCandidate{id: "N1", direction: "N", amber: 255, clear: 400, passage: 400, sigma: 50}
	end := first.clear + p.release
	follower := func(amber, sigma float64) gateCandidate {
		return gateCandidate{id: "S1", direction: "S", amber: amber, clear: amber + p.lead, passage: amber + p.lead, sigma: sigma}
	}
	pair := gateJoinPair{"N1", "S1"}
	both := map[gateJoinPair]bool{pair: true, {"S1", "N1"}: true}
	fit := func(cands []gateCandidate, issue float64, joined map[gateJoinPair]bool, locked map[string]bool) ([]GateWindow, map[gateJoinPair]narrowDecision) {
		stock := map[gateJoinPair]narrowDecision{}
		rows, _ := fitGateCyclesNarrow(cands, p, .6, locked, true, &narrowState{issue: issue, prior: map[gateJoinPair]narrowDecision{}, stock: stock, joined: joined})
		return rows, stock
	}
	isJoined := func(rows []GateWindow) bool {
		return len(rows) == 1 && !rows[0].Unsupported && len(rows[0].IDs) == 2
	}
	ahead := first.amber - 3*gateKeepLead
	b := follower(end-5, 50) // join probability one half, no opening at all
	rows, stock := fit([]gateCandidate{first, b}, ahead, both, map[string]bool{})
	if !isJoined(rows) || rows[0].Start != first.amber || rows[0].End != b.clear+p.release || stock[pair] != narrowOrdinary {
		t.Fatalf("a pair joined at the previous refresh stays one closure: rows=%+v decision=%v", rows, stock[pair])
	}
	split := func(name string, rows []GateWindow, stock map[gateJoinPair]narrowDecision) {
		t.Helper()
		if isJoined(rows) || stock[pair] != narrowApart {
			t.Fatalf("%s: want the stock split, got rows=%+v decision=%v", name, rows, stock[pair])
		}
		if len(rows) != 2 || rows[1].Unsupported || rows[1].Start < rows[0].End+gateMinOpen {
			t.Fatalf("%s: a split must leave an opening of at least %v s, got %+v", name, gateMinOpen, rows)
		}
	}
	rows, stock = fit([]gateCandidate{first, b}, ahead, nil, map[string]bool{})
	split("not joined at the previous refresh", rows, stock)
	rows, stock = fit([]gateCandidate{first, follower(end+5, 50)}, ahead, both, map[string]bool{})
	split("join probability under gateKeepTheta", rows, stock)
	rows, stock = fit([]gateCandidate{first, follower(end+gateMinOpen, 150)}, ahead, both, map[string]bool{})
	split("the estimates leave a minimum opening", rows, stock)
	rows, stock = fit([]gateCandidate{first, b}, first.amber-gateKeepLead, both, map[string]bool{})
	split("first closing within gateKeepLead", rows, stock)
	rows, stock = fit([]gateCandidate{first, b}, first.amber-gateKeepMaxLead-1, both, map[string]bool{})
	split("first closing beyond gateKeepMaxLead", rows, stock)
	rows, stock = fit([]gateCandidate{first, b}, ahead, both, map[string]bool{"S1": true})
	if isJoined(rows) {
		t.Fatalf("an observed follower closing is never kept joined: %+v", rows)
	}
	// A train behind that the follower would join under the ordinary rules once queued.
	behind := gateCandidate{id: "N2", direction: "N", amber: end + p.reopen + 45, sigma: 50}
	behind.clear, behind.passage = behind.amber+p.lead, behind.amber+p.lead
	rows, stock = fit([]gateCandidate{first, b, behind}, ahead, both, map[string]bool{})
	if len(rows) != 2 || len(rows[0].IDs) != 1 || len(rows[1].IDs) != 2 || stock[pair] != narrowApart {
		t.Fatalf("a competing ordinary pairing takes the follower: rows=%+v decision=%v", rows, stock[pair])
	}
}

// The solver keeps a joined pair across refreshes through the gate input, and joinedPairs records
// exactly the supported two-train closures, in both orders.
func TestGateForecastKeepsJoinedPair(t *testing.T) {
	const now = 1800000000
	p := crossingGateParams("sydney", nil)
	a := now + 300.0
	estimates := func(b float64) map[string]map[Key]Estimate {
		return map[string]map[Key]Estimate{
			"N1": {{Code: "cx", Event: "sydney"}: {a, a - 64, a + 64}},
			"S1": {{Code: "cx", Event: "sydney"}: {b, b - 64, b + 64}},
		}
	}
	in := GateInput{Issue: now, Theta: .6, Directions: map[string]string{"N1": "N", "S1": "S"}}
	in.Forecasts = estimates(a + p.release - 65 + p.lead) // well inside the first closure
	w, _, _ := gateForecast(in)
	if len(w["sydney"]) != 1 || len(w["sydney"][0].IDs) != 2 {
		t.Fatalf("fixture: want an ordinary join, got %+v", w["sydney"])
	}
	joined := joinedPairs(w)
	if !joined["sydney"][gateJoinPair{"N1", "S1"}] || !joined["sydney"][gateJoinPair{"S1", "N1"}] || len(joined["sydney"]) != 2 {
		t.Fatalf("joinedPairs: %v", joined)
	}
	in.Forecasts = estimates(a + p.release - 5 + p.lead) // join probability one half
	if w, _, _ = gateForecast(in); len(w["sydney"]) != 2 {
		t.Fatalf("without the previous join the stock fit splits: %+v", w["sydney"])
	}
	in.narrowJoined = joined
	if w, _, _ = gateForecast(in); len(w["sydney"]) != 1 || len(w["sydney"][0].IDs) != 2 {
		t.Fatalf("the previous join is kept: %+v", w["sydney"])
	}
	if got := joinedPairs(map[string][]GateWindow{"sydney": {
		{IDs: []string{"A"}}, {IDs: []string{"B", "C"}, Unsupported: true}, {IDs: []string{"D", "E"}},
	}}); len(got["sydney"]) != 2 || !got["sydney"][gateJoinPair{"E", "D"}] {
		t.Fatalf("joinedPairs must list only supported two-train closures: %v", got)
	}
}
