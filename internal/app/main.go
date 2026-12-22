package app

import (
	"context"
	"log"
	"net/http"
	"os"
	"sync"
	"time"
)

var dublin, _ = time.LoadLocation("Europe/Dublin")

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

// Run starts the application poller and serves the public HTTP endpoints.
func Run() {
	s := &Store{reports: newClosureReports(), snap: Snapshot{Mode: "loading", Crossings: crossings}, tracker: NewTracker()}
	if os.Getenv("CW_FORECAST_MODEL") != "legacy" {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		var err error
		s.cw31, err = newCW31(ctx)
		cancel()
		if err != nil {
			log.Fatalf("initialize cw3.1: %v", err)
		}
		s.cw31.configureResume()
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
