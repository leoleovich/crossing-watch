package main

import (
	"context"
	"embed"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
	_ "time/tzdata"
)

//go:embed index.html manifest.webmanifest sw.js favicon.ico icon.svg icon.png icon-512.png robots.txt sitemap.xml
var assets embed.FS
var dublin, _ = time.LoadLocation("Europe/Dublin")

const api = "https://api.irishrail.ie/realtime/realtime.asmx/getStationDataByCodeXML"

type Crossing struct {
	ID   string  `json:"id"`
	Name string  `json:"name"`
	Km   float64 `json:"-"`
	Lat  float64 `json:"lat"`
	Lon  float64 `json:"lon"`
	Lead int64   `json:"-"`
}

// Distances along the mapped rail corridor from the Pearse GTFS reference.
// Crossing and stop points are projected onto the NTA DART track shape.
// These are map measurements, not surveyed positions or signalling distances.
var crossings = []Crossing{
	{"lansdowne", "Lansdowne Road", 1.647, 53.3340625, -6.2290937, 135},
	{"serpentine", "Serpentine Avenue", 2.141, 53.3305668, -6.2244976, 150},
	{"sandymount", "Sandymount Avenue", 2.535, 53.3277743, -6.2208420, 150},
	{"sydney", "Sydney Parade Avenue", 3.506, 53.3209402, -6.2117572, 150},
	{"merrion", "Merrion Gates", 4.183, 53.3163946, -6.2049591, 150},
}
var stations = map[string]float64{
	"CNLLY": -1.241, "TARA": -.633, "PERSE": 0, "GCDK": .820,
	"LDWNE": 1.663, "SMONT": 2.519, "SIDNY": 3.527, "BTSTN": 5.146,
	"BROCK": 6.502, "SEAPT": 7.495, "SHILL": 8.451, "DLERY": 9.684,
}

type Board struct {
	XMLName xml.Name `xml:"ArrayOfObjStationData"`
	Rows    []Row    `xml:"objStationData"`
}
type Row struct {
	Code                 string `xml:"Traincode"`
	Date                 string `xml:"Traindate"`
	Direction            string `xml:"Direction"`
	Kind                 string `xml:"Traintype"`
	Origin               string `xml:"Origin"`
	Destination          string `xml:"Destination"`
	Arrival              string `xml:"Exparrival"`
	Departure            string `xml:"Expdepart"`
	Due                  string `xml:"Duein"`
	Status               string `xml:"Status"`
	ServerTime           string `xml:"Servertime"`
	Location             string `xml:"Locationtype"`
	LastLocation         string
	Late                 string
	Station              string `xml:"-"`
	A, D                 int64  `xml:"-"`
	FallbackA, FallbackD bool   `xml:"-"`
}
type Train struct {
	ID          string `json:"id"`
	Code        string `json:"code"`
	Direction   string `json:"direction"`
	Kind        string `json:"kind"`
	ETA         int64  `json:"eta"`
	Uncertainty int64  `json:"uncertainty"`
	Basis       string `json:"basis"`
	PassThrough bool   `json:"passThrough,omitempty"`
}
type Window struct {
	Start                   int64   `json:"start"`
	End                     int64   `json:"end"`
	Trains                  []Train `json:"trains"`
	NominalCount            int     `json:"nominalCount"`
	RiskStart               int64   `json:"riskStart"`
	RiskEnd                 int64   `json:"riskEnd"`
	EstimatedBreakBefore    int64   `json:"estimatedBreakBefore,omitempty"`
	GateForecastUnavailable bool    `json:"gateForecastUnavailable,omitempty"`
	CandidateTrains         []Train `json:"candidateTrains,omitempty"`
}
type TimingHint struct {
	ID      string `json:"id"`
	Start   int64  `json:"start,omitempty"`
	End     int64  `json:"end,omitempty"`
	Station string `json:"station,omitempty"`
}
type Snapshot struct {
	ForecastModel       string                     `json:"forecastModel,omitempty"`
	ValidatedGateCycles bool                       `json:"validatedGateCycles,omitempty"`
	RecentClosures      map[string]closureEstimate `json:"recentClosures,omitempty"`
	Fetched             int64                      `json:"fetched"`
	Mode                string                     `json:"mode"`
	Boards              []string                   `json:"boards"`
	Errors              []string                   `json:"errors"`
	Crossings           []Crossing                 `json:"crossings"`
	Windows             map[string][]Window        `json:"windows"`
	Stats               TrackerStats               `json:"tracker"`
	Version             string                     `json:"version,omitempty"`
	CrossingConflicts   map[string][]string        `json:"crossingConflicts,omitempty"`
	TimingPending       map[string][]TimingHint    `json:"timingPending,omitempty"`
	Reasons             []Reason                   `json:"reasons,omitempty"`
}

func clock(s string, ref time.Time) int64 {
	if s == "" || s == "-" || s == "00:00" || s == "00:00:00" {
		return 0
	}
	t, e := time.Parse("15:04:05", s)
	if e != nil {
		t, e = time.Parse("15:04", s)
	}
	if e != nil {
		return 0
	}
	ref = ref.In(dublin)
	best := time.Time{}
	for _, day := range []int{-1, 0, 1} {
		b := ref.AddDate(0, 0, day)
		v := time.Date(b.Year(), b.Month(), b.Day(), t.Hour(), t.Minute(), t.Second(), 0, dublin)
		if best.IsZero() || math.Abs(v.Sub(ref).Seconds()) < math.Abs(best.Sub(ref).Seconds()) {
			best = v
		}
	}
	return best.Unix()
}
func boardSourceTime(value string) time.Time {
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.999999999", "2006-01-02T15:04:05", "2006-01-02 15:04:05"} {
		if t, err := time.ParseInLocation(layout, value, dublin); err == nil {
			return t
		}
	}
	return time.Time{}
}

func parseBoard(data []byte, code string, now time.Time) ([]Row, error) {
	var b Board
	if e := xml.Unmarshal(data, &b); e != nil {
		return nil, e
	}
	out := []Row{}
	var newest time.Time
	for _, r := range b.Rows {
		if t := boardSourceTime(r.ServerTime); t.After(newest) {
			newest = t
		}
		if r.Code == "" || strings.Contains(strings.ToLower(r.Status), "cancel") {
			continue
		}
		due, e := strconv.Atoi(r.Due)
		ref := now
		if e == nil {
			ref = now.Add(time.Duration(due) * time.Minute)
		}
		r.A = clock(r.Arrival, ref)
		r.D = clock(r.Departure, ref)
		r.FallbackA = r.A == 0
		r.FallbackD = r.D == 0
		if r.A == 0 && r.D == 0 && e == nil {
			r.A = ref.Unix()
			r.D = r.A
		}
		if r.A == 0 {
			r.A = r.D
		}
		if r.D == 0 || r.D < r.A-60 || r.D-r.A > 900 {
			r.FallbackD = true
			r.D = r.A
		}
		if r.A == 0 {
			continue
		}
		r.Station = code
		out = append(out, r)
	}
	if !newest.IsZero() && math.Abs(newest.Sub(now).Seconds()) > 180 {
		return nil, fmt.Errorf("stale feed timestamp")
	}
	return out, nil
}
func norm(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, strings.ToLower(s))
}
func side(s string) string {
	n := strings.TrimPrefix(norm(s), "dublin")
	for _, p := range strings.Fields("sandymount sydneyparade booterstown blackrock seapoint salthill dunlaoghaire sandycove glenageary dalkey killiney shankill woodbrook bray greystones kilcoole wicklow rathdrum arklow gorey enniscorthy wexford rosslare") {
		if strings.HasPrefix(n, p) {
			return "S"
		}
	}
	for _, p := range strings.Fields("grandcanaldock pearse tarastreet connolly clontarf killester harmonstown raheny kilbarrack howth sutton bayside malahide portmarnock clongriffin drogheda dundalk balbriggan skerries rush donabate maynooth m3parkway hazelhatch newbridge portlaoise kildare dunboyne belfast") {
		if strings.HasPrefix(n, p) {
			return "N"
		}
	}
	return ""
}

var client = &http.Client{Timeout: 9 * time.Second}

func fetch(ctx context.Context, code string) ([]Row, error) {
	req, e := http.NewRequestWithContext(ctx, "GET", api+"?StationCode="+url.QueryEscape(code), nil)
	if e != nil {
		return nil, e
	}
	req.Header.Set("User-Agent", "CrossingWatch/0.5 personal journey planner")
	resp, e := client.Do(req)
	if e != nil {
		return nil, e
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	data, e := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if e != nil {
		return nil, e
	}
	return parseBoard(data, code, time.Now())
}

const forecastFallbackMaxAge = 5 * 60 // seconds from the original healthy forecast

// A mostly missing primary feed should not displace a useful forecast
// from the preceding poll. Late movement details alone are not this outage.
func primaryFeedInterrupted(snapshot Snapshot) bool {
	return snapshot.Mode == "unavailable" ||
		snapshot.Mode == "partial" && !snapshot.Stats.CurrentFeed && len(snapshot.Boards) < len(stations)/2
}

// Never change the forecast's issue time or extrapolate a new closure just
// because upstream fails. Keep failed polls independently visible in diagnostics.
func forecastForDisplay(current, last Snapshot, now int64) Snapshot {
	if current.ForecastModel == "cw3.1" && (current.Mode == "unavailable" || current.Fetched > 0 && now-current.Fetched >= snapshotFresh) {
		current.Mode = "unavailable"
		current.Windows = nil
		return current
	}
	stale := current.Fetched > 0 && now-current.Fetched >= snapshotFresh
	if !primaryFeedInterrupted(current) && !stale {
		return current
	}
	if last.Fetched > 0 && now >= last.Fetched && now-last.Fetched < forecastFallbackMaxAge {
		last.Mode = "cached"
		last.Reasons = append(append([]Reason(nil), last.Reasons...),
			Reason{"feed_unavailable_cached", "Showing the last forecast while the live feed is unavailable", 0})
		return last
	}
	if stale && current.Mode != "unavailable" {
		return Snapshot{Fetched: current.Fetched, Mode: "unavailable", Version: current.Version, Crossings: current.Crossings,
			Reasons: []Reason{{"snapshot_stale", "Last completed poll is too old", 0}}}
	}
	return current
}

func retryPollDelay(base time.Duration, failures int) time.Duration {
	switch failures {
	case 1:
		return min(base, 8*time.Second)
	case 2:
		return min(base, 15*time.Second)
	case 3:
		return min(base, 30*time.Second)
	default:
		return base
	}
}

type Store struct {
	cw31          *cw31Engine
	reports       *closureReports
	clock         func() int64 // optional clock for deterministic replay
	mu            sync.RWMutex
	snap          Snapshot
	lastUsable    Snapshot
	approach      approachBias // polling goroutine only
	tracker       *Tracker
	diag          DiagnosticSnapshot
	boardStatus   map[string]FeedStatus // polling goroutine only
	currentStatus FeedStatus
	pollSequence  uint64
	timingCache   map[string]map[string]timingReference // polling goroutine only
	movementCarry map[string]map[string]carryEstimate   // polling goroutine only
}

func (s *Store) nowSeconds() int64 {
	if s.clock != nil {
		return s.clock()
	}
	return time.Now().Unix()
}

func main() {
	s := &Store{reports: newClosureReports(), snap: Snapshot{Mode: "loading", Crossings: crossings}, tracker: NewTracker()}
	if os.Getenv("CW_FORECAST_MODEL") != "legacy" {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		var err error
		s.cw31, err = newCW31(ctx)
		cancel()
		if err != nil {
			log.Fatalf("initialize cw3.1: %v", err)
		}
	}
	go func() {
		failed := 0
		for {
			s.poll(context.Background())
			s.mu.RLock()
			interrupted := primaryFeedInterrupted(s.snap)
			s.mu.RUnlock()
			if interrupted {
				failed++
			} else {
				failed = 0
			}
			time.Sleep(retryPollDelay(pollInterval(), failed))
		}
	}()
	addr := os.Getenv("ADDR")
	if addr == "" {
		addr = "127.0.0.1:8080"
	}
	log.Printf("Crossing Watch on %s", addr)
	log.Fatal((&http.Server{Addr: addr, Handler: s.handler(), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 30 * time.Second}).ListenAndServe())
}

func (s *Store) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/debug", s.debugHandler)
	mux.HandleFunc("/api/closure-report", func(w http.ResponseWriter, r *http.Request) { s.reports.submit(w, r, s.nowSeconds()) })
	mux.HandleFunc("/api/forecast", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		n := s.nowSeconds()
		s.mu.RLock()
		v := forecastForDisplay(s.snap, s.lastUsable, n)
		s.mu.RUnlock()
		s.reports.forecast(&v, n)
		json.NewEncoder(w).Encode(v)
	})
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok\n")) })
	mux.HandleFunc("/api/metrics", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		s.mu.RLock()
		defer s.mu.RUnlock()
		json.NewEncoder(w).Encode(s.snap.Stats)
	})
	static := http.FileServer(http.FS(assets))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" || r.URL.Path == "/index.html" || r.URL.Path == "/sw.js" {
			w.Header().Set("Cache-Control", "no-cache, must-revalidate")
		}
		static.ServeHTTP(w, r)
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Keep public JSON accessible but out of search results.
		if strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/health" || r.URL.Query().Get("demo") == "1" {
			w.Header().Set("X-Robots-Tag", "noindex")
		}
		mux.ServeHTTP(w, r)
	})
}

func (r *Row) UnmarshalXML(d *xml.Decoder, start xml.StartElement) error {
	for {
		tok, e := d.Token()
		if e != nil {
			return e
		}
		switch x := tok.(type) {
		case xml.StartElement:
			var v string
			if e = d.DecodeElement(&v, &x); e != nil {
				return e
			}
			v = strings.TrimSpace(v)
			switch strings.ToLower(x.Name.Local) {
			case "traincode":
				r.Code = v
			case "traindate":
				r.Date = v
			case "direction":
				r.Direction = v
			case "traintype":
				r.Kind = v
			case "origin":
				r.Origin = v
			case "destination":
				r.Destination = v
			case "exparrival":
				r.Arrival = v
			case "expdepart":
				r.Departure = v
			case "duein":
				r.Due = v
			case "status":
				r.Status = v
			case "servertime":
				r.ServerTime = v
			case "locationtype":
				r.Location = v
			case "lastlocation":
				r.LastLocation = v
			case "late":
				r.Late = v
			}
		case xml.EndElement:
			if x.Name == start.Name {
				return nil
			}
		}
	}
}
