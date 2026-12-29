package app

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"sort"
	"strings"
	"sync"
)

const reportDisplayAge = 120
const reportSubmitAge = 600
const reportLimit = 256
const reportMaxAge = 24 * 60 * 60

type closureEstimate struct {
	ID    string `json:"id"`
	Start int64  `json:"start"`
	End   int64  `json:"end"`
}
type savedEstimate struct {
	closureEstimate
	crossing string
	key      string
	issued   int64
}
type closureObservation struct {
	Crossing       string `json:"crossing"`
	ForecastIssued int64  `json:"forecastIssued"`
	ForecastStart  int64  `json:"forecastStart"`
	ForecastEnd    int64  `json:"forecastEnd"`
	Closed         int64  `json:"closed"`
	Opened         int64  `json:"opened"`
}
type closureReports struct {
	mu      sync.Mutex
	known   map[string]savedEstimate
	reports []retainedObservation
}
type retainedObservation struct {
	observation closureObservation
	received    int64
}

func newClosureReports() *closureReports {
	return &closureReports{known: map[string]savedEstimate{}}
}
func (c *closureReports) prune(n int64) {
	i := 0
	for i < len(c.reports) && c.reports[i].received <= n-reportMaxAge {
		i++
	}
	if i > 0 {
		copy(c.reports, c.reports[i:])
		c.reports = c.reports[:len(c.reports)-i]
	}
}

// Copy only the anonymous observation fields; never expose tokens or receiver metadata.
func (c *closureReports) observations(n int64) []closureObservation {
	entries := make([]closureObservation, 0)
	if c == nil {
		return entries
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.prune(n)
	for _, e := range c.reports {
		entries = append(entries, e.observation)
	}
	return entries
}

// remember sees every accepted published forecast, regardless of site traffic.
// The same eligibility, retention and bounded anonymous estimate table used by
// a chart read apply here; it does not attach or mutate response state.
func (c *closureReports) remember(s Snapshot, n int64) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.rememberLocked(s, n)
}

func (c *closureReports) rememberLocked(s Snapshot, n int64) {
	for key, e := range c.known {
		if e.End < n-reportSubmitAge || e.issued < n-3600 {
			delete(c.known, key)
		}
	}
	if (s.Mode == "live" || s.Mode == "partial" || s.Mode == "degraded") && s.Fetched > 0 && n-s.Fetched < 120 {
		for crossing, ws := range s.Windows {
			for i, w := range ws {
				if w.GateForecastUnavailable || w.Start >= w.End || w.Start > n+300 || w.End < n-reportDisplayAge || len(w.Trains) == 0 {
					continue
				}
				overlap := false
				for j, z := range ws {
					if i != j && z.Start <= w.End && w.Start <= z.End {
						overlap = true
						break
					}
				}
				if overlap {
					continue
				}
				ids := make([]string, 0, len(w.Trains))
				for _, tr := range w.Trains {
					if tr.ID != "" {
						ids = append(ids, tr.ID)
					}
				}
				if len(ids) != len(w.Trains) {
					continue
				}
				sort.Strings(ids)
				key := crossing + ":" + strings.Join(ids, ";")
				old, seen := c.known[key]
				if seen && (s.Fetched <= old.issued || old.End <= n && (old.Start == w.Start && old.End == w.End || w.Start > n)) {
					continue
				}
				if !seen && len(c.known) >= 512 {
					continue
				}
				if seen && old.Start == w.Start && old.End == w.End {
					continue
				}
				var b [16]byte
				if _, err := rand.Read(b[:]); err != nil {
					continue
				}
				c.known[key] = savedEstimate{closureEstimate: closureEstimate{ID: hex.EncodeToString(b[:]), Start: w.Start, End: w.End}, crossing: crossing, key: key, issued: s.Fetched}
				// Keep an earlier estimate reportable while a form may already be open.
				if seen && old.End <= n && len(c.known) < 512 {
					c.known[key+":"+old.ID] = old
				}
			}
		}
	}
}

func (c *closureReports) forecast(s *Snapshot, n int64) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.rememberLocked(*s, n)
	for k, e := range c.known {
		if k != e.key || e.End > n || e.End <= n-reportDisplayAge {
			continue
		}
		if s.RecentClosures == nil {
			s.RecentClosures = map[string]closureEstimate{}
		}
		if p, exists := s.RecentClosures[e.crossing]; !exists || e.End > p.End {
			s.RecentClosures[e.crossing] = e.closureEstimate
		}
	}
}
func (c *closureReports) submit(w http.ResponseWriter, r *http.Request, n int64) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != "POST" {
		w.Header().Set("Allow", "POST")
		http.Error(w, "Method not allowed", 405)
		return
	}
	if c == nil {
		http.Error(w, "Reports unavailable", 503)
		return
	}
	if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		http.Error(w, "Cross-site request", 403)
		return
	}
	med, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if med != "application/json" {
		http.Error(w, "Expected JSON", 415)
		return
	}
	var p struct {
		ID     string `json:"id"`
		Closed int64  `json:"closed"`
		Opened int64  `json:"opened"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
	dec.DisallowUnknownFields()
	if dec.Decode(&p) != nil || dec.Decode(new(any)) != io.EOF || len(p.ID) != 32 || p.Closed <= 0 || p.Opened < p.Closed || p.Opened > n || p.Opened-p.Closed > 1800 {
		http.Error(w, "Check the two times", 400)
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	var e savedEstimate
	for _, x := range c.known {
		if x.ID == p.ID {
			e = x
			break
		}
	}
	if e.ID == "" || e.End > n || n-e.End > reportSubmitAge {
		http.Error(w, "Estimate expired", 410)
		return
	}
	a, b := e.Start/60*60, e.End/60*60
	if p.Closed < a-600 || p.Closed > a+600 || p.Opened < b-600 || p.Opened > b+600 {
		http.Error(w, "Times are too far from the estimate", 400)
		return
	}
	result := closureObservation{e.crossing, e.issued, e.Start, e.End, p.Closed, p.Opened}
	if !c.save(result, n) {
		http.Error(w, "Report limit reached", http.StatusTooManyRequests)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write([]byte("{\"saved\":true}\n"))
}

// Called under mu. Suppress retries without retaining a device identifier.
func (c *closureReports) save(o closureObservation, n int64) bool {
	c.prune(n)
	variations := 0
	for _, e := range c.reports {
		prev := e.observation
		if prev.Crossing != o.Crossing || prev.ForecastStart != o.ForecastStart || prev.ForecastEnd != o.ForecastEnd {
			continue
		}
		if prev.Closed == o.Closed && prev.Opened == o.Opened {
			return true
		}
		variations++
	}
	if variations >= 12 || len(c.reports) >= reportLimit {
		return false
	}
	c.reports = append(c.reports, retainedObservation{o, n})
	return true
}
