package native

import "testing"

func TestSerializeSubsecondExpiryDoesNotBlankOtherCrossings(t *testing.T) {
	const epoch = int64(1800000000)
	byID := map[string]Train{"local-a": {ID: "local-a", Code: "local", Direction: "N", Kind: "DART"}}
	for _, offset := range []int{0, 3600} {
		n := float64(epoch) + float64(offset)
		raw := map[string][]GateWindow{
			"lansdowne":  {{Start: n - 30, End: n + .5, IDs: []string{"local-a"}}},
			"serpentine": {{Start: n - 30, End: n + .51, IDs: []string{"local-a"}}},
			"merrion":    {{Start: n + 60, End: n + 90, IDs: []string{"local-a"}}},
		}
		got, err := serializeForecast(epoch, offset, raw, nil, nil, byID, func(_, _ string) (float64, bool) {
			return n, true
		})
		if err != nil || !got.Available || len(got.Windows["lansdowne"]) != 0 ||
			len(got.Windows["serpentine"]) != 1 || got.Windows["serpentine"][0].End != epoch+1 ||
			len(got.Windows["merrion"]) != 1 || got.Windows["merrion"][0].Start != epoch+60 {
			t.Fatalf("offset %d: forecast %+v error %v", offset, got, err)
		}
	}
}

func TestSerializeHeldFollowerWithItsPublishedETA(t *testing.T) {
	const epoch = int64(1800000000)
	n := float64(epoch)
	byID := map[string]Train{"local-a": {ID: "local-a", Direction: "N"}, "local-b": {ID: "local-b", Direction: "N"}}
	cross := map[string]map[Key]Estimate{
		"local-a": {{Code: "cx", Event: "lansdowne"}: {n + 140, n + 135, n + 145}},
		"local-b": {{Code: "cx", Event: "lansdowne"}: {n + 180, n + 175, n + 185}},
	}
	raw := map[string][]GateWindow{"lansdowne": {
		{Start: n, End: n + 165, IDs: []string{"local-a"}},
		{Start: n + 185, End: n + 260, IDs: []string{"local-b"}},
	}}
	got, err := serializeForecast(epoch, 0, raw, map[string]map[string]float64{"lansdowne": {"local-b": n + 235}}, cross, byID,
		func(_, _ string) (float64, bool) { return 0, false })
	if err != nil {
		t.Fatal(err)
	}
	w := got.Windows["lansdowne"][1]
	if w.Members[0].ETA != epoch+235 || w.EstimatedBreakBefore != 20 {
		t.Fatalf("inconsistent train and road forecasts: %+v", w)
	}
}
