package native

import (
	"crossingwatch/internal/corridor"
	"crossingwatch/internal/cw31/history"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"sort"
	"strings"
	"testing"
)

type stationReplayMetrics struct {
	Pairs    int
	Missing  int
	Beyond30 int
	Over120  int
	MAE      float64
	P90      int
}

type stationReplayScore struct {
	stationReplayMetrics
	errorSeconds []float64
}

func (s *stationReplayScore) record(anchor, truth float64, eta Estimate, found bool) {
	s.Pairs++
	if !found || math.IsNaN(eta[0]) || math.IsInf(eta[0], 0) || eta[0] <= anchor {
		s.Missing++
		return
	}
	if eta[0]-anchor > 1800 {
		s.Beyond30++
	}
	err := math.Abs(eta[0] - truth)
	s.errorSeconds = append(s.errorSeconds, err)
	if err > 120 {
		s.Over120++
	}
}

func (s *stationReplayScore) summarize() stationReplayMetrics {
	m := s.stationReplayMetrics
	if len(s.errorSeconds) == 0 {
		return m
	}
	for _, err := range s.errorSeconds {
		m.MAE += err
	}
	m.MAE = math.Round(100*m.MAE/float64(len(s.errorSeconds))) / 100
	sort.Float64s(s.errorSeconds)
	m.P90 = int(math.Ceil(s.errorSeconds[int(math.Ceil(0.9*float64(len(s.errorSeconds))))-1]))
	return m
}

// Adjacent copies of the same movement may appear as both a public call
// and a timing point. Keep the public call; don't guess which is which
// when the actual stamps disagree.
func replayStationRoute(raw []history.HistoricalStop) []history.HistoricalStop {
	stops := make([]history.HistoricalStop, 0, len(raw))
	seen := map[string]bool{}
	for _, s := range raw {
		if seen[s.Code] {
			last := &stops[len(stops)-1]
			if last.Code != s.Code || last.Arrival != s.Arrival || last.Departure != s.Departure {
				return nil
			}
			if !replayPublicCall(*last) && replayPublicCall(s) {
				*last = s
			}
			continue
		}
		seen[s.Code] = true
		stops = append(stops, s)
	}
	return stops
}

func replayPublicCall(s history.HistoricalStop) bool {
	return s.ScheduledA != s.ScheduledD
}

func TestStationDropoutReplay(t *testing.T) {
	engine, err := NewEngine()
	if err != nil {
		t.Fatal(err)
	}
	scores := map[string]*stationReplayScore{}
	add := func(key string, anchor, actual float64, eta Estimate, ok bool) {
		if scores[key] == nil {
			scores[key] = &stationReplayScore{}
		}
		scores[key].record(anchor, actual, eta, ok)
	}
	var unlabelled, nonChronological int
	trips := map[string]bool{}
	for _, date := range []string{"2026-12-10", "2026-12-11"} {
		d, err := NewDay(date, engine.history)
		if err != nil {
			t.Fatal(err)
		}
		for _, hist := range d.HistoryDates {
			if hist >= date {
				t.Fatal("replay includes future or same-day history")
			}
		}
		rows, err := engine.history.Day(date)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range rows {
			if trainKind(r.Code) != "DART" || r.Direction != "S" && r.Direction != "N" {
				continue
			}
			stops := replayStationRoute(r.Stops)
			if len(stops) < 2 {
				continue
			}
			id := r.Code + "|" + date
			if trips[id] {
				t.Fatalf("duplicate service %s", id)
			}
			trips[id] = true
			route := make([]string, 0, len(stops))
			schedule := make(map[string][2]float64, len(stops))
			for _, s := range stops {
				route = append(route, s.Code)
				schedule[s.Code] = [2]float64{s.ScheduledA, s.ScheduledD}
			}

			// Target the nearby operator events the crossing forecast consumes:
			// configured triggers and the station departures/arrivals bracketing
			// each crossing. Deduplicate events shared by more than one crossing.
			gateKeys := map[Key]bool{}
			for _, cx := range CrossingOrder {
				approach, exit, ok := corridor.Bracket(r.Direction, CX[cx], route)
				if !ok {
					continue
				}
				if k, ok := gateTrigger(cx, r.Direction); ok {
					gateKeys[k] = true
				}
				gateKeys[Key{Code: approach, Event: "D"}] = true
				gateKeys[Key{Code: exit, Event: "A"}] = true
			}
			type event struct {
				key Key
				at  float64
			}
			events := make([]event, 0, 2*len(stops))
			for _, s := range stops {
				a, dep := s.Arrival, s.Departure
				if !replayPublicCall(s) || a != 0 && dep != 0 && dep < a {
					a, dep = 0, 0
				}
				if s.ScheduledA == 0 {
					a = 0
				}
				if s.ScheduledD == 0 {
					dep = 0
				}
				events = append(events, event{Key{Code: s.Code, Event: "A"}, a}, event{Key{Code: s.Code, Event: "D"}, dep})
			}

			for i, src := range events {
				if src.at == 0 {
					continue
				}
				targets := make([]Key, 0, len(gateKeys))
				for _, dst := range events[i+1:] {
					if gateKeys[dst.key] {
						targets = append(targets, dst.key)
					}
				}
				if len(targets) == 0 {
					continue
				}
				anchor := src.at
				// Later timestamps are scoring labels only, not model input.
				results := d.forecaster.PredictTrain(id, anchor, Anchor{Code: src.key.Code, Event: src.key.Event, Time: anchor}, route, r.Direction, "DART", schedule, targets, nil, nil, nil)
				for _, dst := range events[i+1:] {
					if !gateKeys[dst.key] {
						continue
					}
					if dst.at == 0 {
						unlabelled++
						continue
					}
					truth := dst.at
					lead := truth - anchor
					var band string
					switch {
					case lead <= 0:
						nonChronological++
						continue
					case lead <= 300:
						band = "00-05m"
					case lead <= 600:
						band = "05-10m"
					case lead <= 900:
						band = "10-15m"
					case lead <= 1200:
						band = "15-20m"
					case lead <= 1800:
						band = "20-30m"
					default:
						continue
					}
					eta, ok := results[dst.key]
					add(date+"/"+band, anchor, truth, eta, ok)
					add(fmt.Sprintf("%s/%s.%s>%s.%s", date, src.key.Code, src.key.Event, dst.key.Code, dst.key.Event), anchor, truth, eta, ok)
				}
			}
		}
	}
	if len(trips) < 350 {
		t.Fatalf("fixture incomplete: only %d trips", len(trips))
	}

	t.Logf("%d services; excluded %d unlabelled target pairs and %d non-increasing pairs (before horizon filter)", len(trips), unlabelled, nonChronological)
	summary := map[string]stationReplayMetrics{}
	for k, s := range scores {
		summary[k] = s.summarize()
	}
	var baseline map[string]stationReplayMetrics
	frozen, err := os.ReadFile("testdata/station-replay-baseline.json")
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(frozen, &baseline); err != nil {
		t.Fatal(err)
	}
	if len(baseline) != len(summary) {
		t.Fatalf("fixture groups: got %d, baseline has %d", len(summary), len(baseline))
	}

	keys := make([]string, 0, len(summary))
	for key := range summary {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		got, want := summary[key], baseline[key]
		if want.Pairs != got.Pairs {
			t.Errorf("%s replay pair count %d != frozen %d", key, got.Pairs, want.Pairs)
			continue
		}
		horizon := !strings.Contains(key, ">")
		if horizon || strings.HasSuffix(key, "/CNLLY.D>GCDK.A") || strings.HasSuffix(key, "/TARA.D>GCDK.D") || strings.HasSuffix(key, "/BRAY.D>SIDNY.D") {
			t.Logf("%s pairs=%d gaps=%d beyond30=%d >120s=%d MAE=%.2fs (%+.2fs) p90=%ds", key, got.Pairs, got.Missing, got.Beyond30, got.Over120, got.MAE, got.MAE-want.MAE, got.P90)
		}
		// An absent ETA or an ETA pushed off the 30-minute forecast are coverage
		// failures, not successes at improving the accuracy of the remainder.
		if got.Missing > want.Missing || got.Missing+got.Beyond30 > want.Missing+want.Beyond30 {
			t.Errorf("%s lost coverage: got %d missing + %d beyond 30 min, frozen %d + %d", key, got.Missing, got.Beyond30, want.Missing, want.Beyond30)
		}
		// When coverage changes, compare error on a fixed denominator.
		// Count a missing ETA as a three-minute error and a >120 s miss,
		// rather than pretending its absolute error is zero.
		errorWithGaps := func(m stationReplayMetrics) float64 {
			return (m.MAE*float64(m.Pairs-m.Missing) + 180*float64(m.Missing)) / float64(m.Pairs)
		}
		if horizon && (errorWithGaps(got) > errorWithGaps(want)+0.01 ||
			got.Over120+got.Missing > want.Over120+want.Missing ||
			got.Missing == want.Missing && got.P90 > want.P90) {
			t.Errorf("%s timing regressed: got %+v, frozen %+v", key, got, want)
		}
		if !horizon && want.Pairs-want.Missing >= 20 && errorWithGaps(got) > errorWithGaps(want)+2 {
			t.Errorf("%s error incl. gaps %.2fs exceeds frozen %.2fs + 2s", key, errorWithGaps(got), errorWithGaps(want))
		}
	}
}
