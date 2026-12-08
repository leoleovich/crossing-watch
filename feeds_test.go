package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestFullPollWithMockedPublicFeeds(t *testing.T) {
	old := client
	defer func() { client = old }()
	now := time.Now().In(dublin)
	date := now.Format("02 Jan 2006")
	a := now.Add(-3 * time.Minute).Format("15:04:05")
	d := now.Add(-2 * time.Minute).Format("15:04:05")
	next := now.Add(4 * time.Minute).Format("15:04:05")
	nextD := now.Add(5 * time.Minute).Format("15:04:05")
	down := false
	client = &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		if down {
			return nil, context.DeadlineExceeded
		}
		var xml string
		switch {
		case strings.HasSuffix(r.URL.Path, "getStationDataByCodeXML"):
			xml = "<ArrayOfObjStationData/>"
			if r.URL.Query().Get("StationCode") == "SMONT" {
				xml = fmt.Sprintf(`<ArrayOfObjStationData><objStationData><Traincode>E100</Traincode><Traindate>%s</Traindate><Direction>Southbound</Direction><TrainType>DART</TrainType><ExpArrival>%s</ExpArrival><ExpDepart>%s</ExpDepart></objStationData></ArrayOfObjStationData>`, date, next, nextD)
			}
		case strings.HasSuffix(r.URL.Path, "getCurrentTrainsXML"):
			xml = fmt.Sprintf(`<ArrayOfObjTrainPositions><objTrainPositions><TrainCode>E100</TrainCode><TrainDate>%s</TrainDate><TrainStatus>R</TrainStatus><Direction>Southbound</Direction><TrainLatitude>53.33</TrainLatitude><TrainLongitude>-6.23</TrainLongitude></objTrainPositions></ArrayOfObjTrainPositions>`, date)
		case strings.HasSuffix(r.URL.Path, "getTrainMovementsXML"):
			if r.URL.Query().Get("TrainId") != "E100" || r.URL.Query().Get("TrainDate") != date {
				return nil, fmt.Errorf("invalid movement query")
			}
			xml = fmt.Sprintf(`<ArrayOfObjTrainMovements><objTrainMovements><TrainCode>E100</TrainCode><TrainDate>%s</TrainDate><LocationCode>LDWNE</LocationCode><LocationOrder>1</LocationOrder><ExpectedArrival>%s</ExpectedArrival><ExpectedDeparture>%s</ExpectedDeparture><Arrival>%s</Arrival></objTrainMovements><objTrainMovements><TrainCode>E100</TrainCode><TrainDate>%s</TrainDate><LocationCode>SMONT</LocationCode><LocationOrder>2</LocationOrder><ExpectedArrival>%s</ExpectedArrival><ExpectedDeparture>%s</ExpectedDeparture></objTrainMovements></ArrayOfObjTrainMovements>`, date, a, d, a, date, next, nextD)
		default:
			return nil, fmt.Errorf("unexpected endpoint")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(xml)), Header: make(http.Header)}, nil
	})}
	s := &Store{tracker: NewTracker()}
	s.poll(context.Background())
	if s.snap.Mode != "live" || s.snap.Stats.Tracked != 1 || s.snap.Stats.MovementFresh != 1 || s.snap.Stats.Held != 1 || len(s.snap.Windows["serpentine"]) != 0 || !hasID(s.snap.CrossingConflicts["serpentine"], trainID("E100", date, now.Unix())) {
		t.Fatalf("unexpected snapshot %+v", s.snap)
	}
	down = true
	s.poll(context.Background())
	display := forecastForDisplay(s.snap, s.lastUsable, time.Now().Unix())
	if s.snap.Mode != "unavailable" || s.snap.Stats.MovementRequests != 0 || display.Mode != "cached" || display.Fetched != s.lastUsable.Fetched ||
		!hasID(display.CrossingConflicts["serpentine"], trainID("E100", date, now.Unix())) {
		t.Fatalf("did not preserve the last good forecast: current=%+v display=%+v", s.snap, display)
	}
}

func TestFeedModeOptionalMovementCoverage(t *testing.T) {
	s := TrackerStats{CurrentFeed: true, Tracked: 45, MovementNeeded: 34, MovementFresh: 31}
	if m := feedMode(len(stations), s); m != "degraded" {
		t.Fatal(m)
	}
	if m := feedMode(len(stations)-1, s); m != "partial" {
		t.Fatal(m)
	}
	if m := feedMode(0, s); m != "unavailable" {
		t.Fatal(m)
	}
	s.CurrentFeed = false
	if m := feedMode(len(stations), s); m != "partial" {
		t.Fatal(m)
	}
	s.CurrentFeed = true
	s.MovementFresh = 34
	if m := feedMode(len(stations), s); m != "live" {
		t.Fatal(m)
	}
	s.Stale = 1
	if m := feedMode(len(stations), s); m != "degraded" {
		t.Fatal(m)
	}
}
