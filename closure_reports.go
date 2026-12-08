package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const reportDisplayAge = 120
const reportSubmitAge = 600
const reportDailyLimit = 256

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
	mu    sync.Mutex
	dir   string
	known map[string]savedEstimate
}

func openClosureReports(dir string) *closureReports {
	if dir == "" || !filepath.IsAbs(dir) {
		return nil
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		log.Print("Closure reports disabled: need a private reports directory")
		return nil
	}
	f, err := os.CreateTemp(dir, ".write-check-")
	if err != nil {
		log.Print("Closure reports disabled: reports directory is not writable")
		return nil
	}
	f.Close()
	os.Remove(f.Name())
	return &closureReports{dir: dir, known: map[string]savedEstimate{}}
}
func (c *closureReports) forecast(s *Snapshot, n int64) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for key, e := range c.known {
		if e.End < n-reportSubmitAge || e.issued < n-3600 {
			delete(c.known, key)
		}
	}
	if (s.Mode == "live" || s.Mode == "partial" || s.Mode == "degraded") && s.Fetched > 0 && n-s.Fetched < 120 {
		for crossing, ws := range s.Windows {
			for i, w := range ws {
				if w.Start >= w.End || w.Start > n+300 || w.End < n-reportDisplayAge || len(w.Trains) == 0 {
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
	if err := c.save(result, n); err != nil {
		if errors.Is(err, errReportLimit) {
			http.Error(w, "Report limit reached", 429)
		} else {
			log.Print("Could not save closure report")
			http.Error(w, "Could not save report", 503)
		}
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write([]byte("{\"saved\":true}\n"))
}

var errReportLimit = errors.New("report limit")

func (c *closureReports) save(o closureObservation, n int64) error {
	day := time.Unix(n, 0).UTC()
	files, err := os.ReadDir(c.dir)
	if err != nil {
		return err
	}
	cutoff := day.AddDate(0, 0, -29).Format("2006-01-02")
	for _, f := range files {
		name := f.Name()
		if len(name) == 16 && strings.HasSuffix(name, ".jsonl") && name[:10] < cutoff {
			if _, err := time.Parse("2006-01-02", name[:10]); err == nil && f.Type().IsRegular() {
				_ = os.Remove(filepath.Join(c.dir, name))
			}
		}
	}
	path := filepath.Join(c.dir, day.Format("2006-01-02")+".jsonl")
	old, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	line, err := json.Marshal(o)
	if err != nil {
		return err
	}
	variations := 0
	for _, prev := range strings.Split(strings.TrimSpace(string(old)), "\n") {
		var saved closureObservation
		if json.Unmarshal([]byte(prev), &saved) == nil && saved.Crossing == o.Crossing && saved.ForecastStart == o.ForecastStart && saved.ForecastEnd == o.ForecastEnd {
			if saved.Closed == o.Closed && saved.Opened == o.Opened {
				return nil
			}
			variations++
		}
	}
	if variations >= 12 || strings.Count(string(old), "\n") >= reportDailyLimit {
		return errReportLimit
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err = f.Write(append(line, '\n')); err != nil {
		return err
	}
	return f.Sync()
}
