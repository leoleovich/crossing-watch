package app

import (
	"testing"
	"time"
)

func TestParser(t *testing.T) {
	ref := time.Date(2026, 12, 7, 9, 0, 0, 0, dublin)
	xml := `<ArrayOfObjStationData xmlns="http://api.irishrail.ie/realtime/"><objStationData><Traincode>E100</Traincode><Traindate>07 Dec 2026</Traindate><ExpArrival>09:06</ExpArrival><ExpDepart>09:07</ExpDepart><Direction>Southbound</Direction><TrainType>DART</TrainType><Duein>6</Duein><Servertime>2026-12-07T09:00:00</Servertime></objStationData><objStationData><TrainCode>E101</TrainCode><Status>Cancelled</Status><Duein>10</Duein></objStationData></ArrayOfObjStationData>`
	r, e := parseBoard([]byte(xml), "LDWNE", ref)
	if e != nil || len(r) != 1 || r[0].D-r[0].A != 60 || r[0].Kind != "DART" {
		t.Fatalf("%+v %v", r, e)
	}
}
func TestDwellSouth(t *testing.T) {
	rows := []Row{{Code: "1", Station: "GCDK", A: 1000, D: 1030, Direction: "Southbound"}, {Code: "1", Station: "LDWNE", A: 1120, D: 1240, Direction: "Southbound"}, {Code: "1", Station: "SMONT", A: 1350, D: 1380, Direction: "Southbound"}}
	x := estimate(rows)
	if len(x["lansdowne"]) != 1 || len(x["serpentine"]) != 1 || x["lansdowne"][0].ETA >= 1120 || x["serpentine"][0].ETA <= 1240 {
		t.Fatal(x)
	}
}
func TestDwellNorth(t *testing.T) {
	rows := []Row{{Code: "1", Station: "GCDK", A: 1350, D: 1380, Direction: "Northbound"}, {Code: "1", Station: "LDWNE", A: 1120, D: 1240, Direction: "Northbound"}, {Code: "1", Station: "SMONT", A: 1000, D: 1030, Direction: "Northbound"}}
	x := estimate(rows)
	if len(x["lansdowne"]) != 1 || len(x["serpentine"]) != 1 || x["lansdowne"][0].ETA <= 1240 || x["serpentine"][0].ETA >= 1120 {
		t.Fatal(x)
	}
}
func TestFiveCrossings(t *testing.T) {
	x := estimate([]Row{{Code: "1", Station: "PERSE", A: 1000, D: 1010, Direction: "Southbound"}, {Code: "1", Station: "DLERY", A: 1800, D: 1810, Direction: "Southbound"}})
	if len(x) != 5 {
		t.Fatal(x)
	}
	for k, v := range x {
		if len(v) != 1 || v[0].Uncertainty != 150 {
			t.Fatal(k, v)
		}
	}
}
func TestMidnight(t *testing.T) {
	ref := time.Date(2026, 12, 7, 23, 58, 0, 0, dublin)
	if got := clock("00:03", ref); got-ref.Unix() != 300 {
		t.Fatal(got)
	}
}
func TestStale(t *testing.T) {
	ref := time.Date(2026, 12, 7, 9, 0, 0, 0, dublin)
	_, err := parseBoard([]byte(`<ArrayOfObjStationData><objStationData><Servertime>2026-12-07T08:30:00</Servertime></objStationData></ArrayOfObjStationData>`), "LDWNE", ref)
	if err == nil {
		t.Fatal("accepted stale data")
	}
}
func TestTerminatingTrain(t *testing.T) {
	x := estimate([]Row{{Code: "1", Station: "LDWNE", A: 1000, D: 1000, Direction: "Southbound", Origin: "Dublin Pearse", Destination: "Lansdowne Road"}})
	if len(x["serpentine"]) != 0 {
		t.Fatal(x)
	}
}

func TestSandymountDwell(t *testing.T) {
	for _, tc := range []struct {
		direction, upstream, downstream string
		after                           bool
	}{
		{"Southbound", "LDWNE", "SIDNY", true},
		{"Northbound", "SIDNY", "LDWNE", false},
	} {
		rows := []Row{{Code: "1", Station: tc.upstream, A: 1000, D: 1030, Direction: tc.direction}, {Code: "1", Station: "SMONT", A: 1200, D: 1500, Direction: tc.direction}, {Code: "1", Station: tc.downstream, A: 1700, D: 1730, Direction: tc.direction}}
		got := estimate(rows)["sandymount"]
		if len(got) != 1 {
			t.Fatalf("%s: %v", tc.direction, got)
		}
		if tc.after && got[0].ETA <= 1500 || !tc.after && got[0].ETA >= 1200 {
			t.Fatalf("%s: crossing ETA %d incorrectly includes or excludes station dwell", tc.direction, got[0].ETA)
		}
	}
}

func TestBoardCancellationSuppliesExactServiceToDropoutGuard(t *testing.T) {
	ref := time.Date(2026, 12, 9, 9, 0, 0, 0, dublin)
	b := []byte(`<ArrayOfObjStationData><objStationData><Traincode>E901</Traincode><Traindate>09 Dec 2026</Traindate><Servertime>2026-12-09T09:00:00</Servertime><Status>Cancelled</Status></objStationData><objStationData><Traincode>E902</Traincode><Traindate>09 Dec 2026</Traindate><Servertime>2026-12-09T08:55:00</Servertime><Status>Cancelled</Status></objStationData></ArrayOfObjStationData>`)
	rows, notices, err := parseBoardUpdates(b, "LDWNE", ref)
	if err != nil || len(rows) != 0 || len(notices) != 1 || notices[0] != "E901|09 Dec 2026" {
		t.Fatalf("parseBoardUpdates: rows=%v notices=%v error=%v", rows, notices, err)
	}
}
