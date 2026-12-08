package main

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
)

func TestGateCycleForecastAPI(t *testing.T) {
	const now = int64(1000)
	c := crossings[0]
	windows := disruptions(c, []Train{
		{ID: "a", Kind: "DART", ETA: 1086, Direction: "N"},
		{ID: "b", Kind: "InterCity", PassThrough: true, ETA: 1120, Direction: "S"},
		{ID: "c", Kind: "DART", ETA: 1173, Direction: "S"},
		{ID: "d", Kind: "DART", ETA: 1200, Direction: "S"},
		{ID: "e", Kind: "DART", ETA: 1260, Direction: "S"},
	}, now)
	s := &Store{clock: func() int64 { return now }, snap: Snapshot{Fetched: now, Crossings: []Crossing{c}, Windows: map[string][]Window{c.ID: windows}}}
	w := httptest.NewRecorder()
	s.handler().ServeHTTP(w, httptest.NewRequest("GET", "/api/forecast", nil))
	var snap Snapshot
	if err := json.Unmarshal(w.Body.Bytes(), &snap); w.Code != 200 || err != nil {
		t.Fatalf("forecast response %d: %v", w.Code, err)
	}
	got := snap.Windows[c.ID]
	if len(got) != 3 || got[0].NominalCount != 3 ||
		got[1].Start > got[0].End || got[1].EstimatedBreakBefore != 0 ||
		got[1].End != 1260-loweringReserve-reopeningEstimate || got[2].Start != 1260-loweringReserve || got[2].Start-got[1].End != reopeningEstimate || got[2].EstimatedBreakBefore != reopeningEstimate {
		t.Fatal(got)
	}
}
