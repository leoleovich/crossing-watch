package native

import "testing"

func TestStationCodeHandlesEitherRoundingTieWithoutWideningCell(t *testing.T) {
	for cell, code := range reportedStationCodes {
		for _, delta := range [][2]float64{{0, 0}, {.5, 0}, {-.5, 0}, {0, .5}, {0, -.5}, {.5, -.5}} {
			tr := Train{ReportedLat: (float64(cell[0]) + delta[0]) / 10000, ReportedLon: (float64(cell[1]) + delta[1]) / 10000}
			if got := reportedStation(tr); got != code {
				t.Fatalf("station code not recognized on quantization boundary: got %q want %q", got, code)
			}
		}
		tr := Train{ReportedLat: (float64(cell[0]) + .5001) / 10000, ReportedLon: float64(cell[1]) / 10000}
		if got := reportedStation(tr); got == code {
			t.Fatal("coordinate outside half-cell incorrectly accepted")
		}
	}
}
