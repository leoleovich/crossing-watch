package app

import (
	"encoding/json"
	"strings"
	"testing"

	"crossingwatch/internal/cw31/native"
)

// An unavailable span carries the gate rule that withheld it, for diagnostics; a supported
// closure does not (CW-05, CW-08).
func TestNativeResponseKeepsUnavailableReason(t *testing.T) {
	src := native.Result{Epoch: 1000, Available: true, Windows: map[string][]native.Window{"serpentine": {
		{Start: 1100, End: 1300, Members: []native.Member{{ID: "a", Code: "E1", Direction: "S", ETA: 1250}}},
		{Start: 1400, End: 1700, Unavailable: true, UnavailableReason: "observed-closing-in-full-cycle",
			Members: []native.Member{{ID: "b", Code: "E2", Direction: "N", ETA: 1550}, {ID: "c", Code: "E3", Direction: "S", ETA: 1600}}},
	}}}
	r := nativeResponse(src)
	ws := r.Windows["serpentine"]
	if len(ws) != 2 || ws[0].UnavailableReason != "" || ws[1].UnavailableReason != "observed-closing-in-full-cycle" ||
		!ws[1].GateForecastUnavailable || len(ws[1].CandidateTrains) != 2 {
		t.Fatalf("reason not carried: %+v", ws)
	}
	b, err := json.Marshal(ws)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(b), `"unavailableReason"`) != 1 {
		t.Fatalf("want the reason only on the unavailable span: %s", b)
	}
}
