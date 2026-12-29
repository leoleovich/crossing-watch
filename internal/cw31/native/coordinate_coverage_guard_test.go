package native

import "testing"

func TestCoordinateCorrectionMustNotHidePreviouslySupportedMembers(t *testing.T) {
	const cx = "serpentine"
	stock := map[string][]GateWindow{cx: {{Start: 1000, End: 1120, IDs: []string{"a"}}, {Start: 1140, End: 1270, IDs: []string{"b"}}}}
	unsupported := map[string][]GateWindow{cx: {{Start: 1000, End: 1270, IDs: []string{"a", "b"}, Unsupported: true}}}
	lost := map[string][]GateWindow{cx: {{Start: 1000, End: 1120, IDs: []string{"a"}}}}
	supported := map[string][]GateWindow{cx: {{Start: 1000, End: 1125, IDs: []string{"a"}}, {Start: 1145, End: 1275, IDs: []string{"b"}}}}
	if retryPreservesCoverage(990, 0, stock, unsupported) {
		t.Fatal("coordinate correction introduced unsupported grouping")
	}
	if retryPreservesCoverage(990, 0, stock, lost) {
		t.Fatal("coordinate correction hid supported member")
	}
	if !retryPreservesCoverage(990, 0, stock, supported) {
		t.Fatal("preserved supported members wrongly rejected")
	}
}
