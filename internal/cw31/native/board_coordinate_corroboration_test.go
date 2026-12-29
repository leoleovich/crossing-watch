package native

import "testing"

func TestCoordinateDepartureRequiresCorroborationAndKeepsOneDecision(t *testing.T) {
	const id = "E123|fixture"
	k := Key{Code: "SMONT", Event: "D"}
	d := &Day{State: NewState(), Routes: map[string]Route{"E123": {Seq: []string{"SIDNY", "SMONT", "LDWNE"}}}, coordinateAnchorEnabled: map[string]bool{}}
	d.State.Meta[id] = TrainMeta{Code: "E123", Direction: "N", Kind: "DART"}
	d.same = &sameDay{ev: map[string]map[Key][]Stamp{id: {k: {{At: 1000, Time: 953}}}}, positionAnchor: map[coordinateAnchorKey]float64{{id, k, 1000}: 950}}
	d.chooseCoordinateDeparture(1000, id)
	v := d.State.CoordinateDecisions[id]
	if v.Accepted || v.Receipt != 1000 || d.coordinateAnchorEnabled[id] {
		t.Fatalf("missing downstream board was accepted: %+v", v)
	}
	d.State.CoordinateDecisions[id] = coordinateAnchorDecision{Station: "SMONT", Direction: "N", Receipt: 1000, Accepted: true}
	d.chooseCoordinateDeparture(1045, id)
	if !d.coordinateAnchorEnabled[id] {
		t.Fatal("previous accepted decision not retained")
	}
	a, ok := d.anchor(id, 1045)
	if !ok || a.Time != 950 {
		t.Fatalf("expected corrected own anchor, got %+v", a)
	}
	// Fresh issue after a later actual stamp, reset the per-issue selection.
	d.coordinateAnchorEnabled = map[string]bool{}
	d.same.ev[id][k] = append(d.same.ev[id][k], Stamp{At: 1060, Time: 965})
	d.chooseCoordinateDeparture(1060, id)
	a, ok = d.anchor(id, 1060)
	if !ok || a.Time != 965 || d.coordinateAnchorEnabled[id] {
		t.Fatal("actual movement lost to an earlier board decision")
	}
}
