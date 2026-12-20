// Package trajectory estimates train movements without feed or gate state.
package trajectory

type Key struct{ Code, Event string }
type Estimate [4]float64 // median, p10, p90, sample count
type Anchor struct {
	Code, Event string
	Time        float64
}
type Constraint struct {
	Key    Key
	Lo, Hi *float64
}
