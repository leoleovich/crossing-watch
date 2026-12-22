package native

// A reused service code can have a different origin or destination today.
// A known endpoint well beyond a crossing rules out that crossing, even if
// the historical timetable includes it. Leave unknown or adjacent endpoints
// alone, and preserve the station targets used by the trajectory estimator.
func (d *Day) routeBoundTargets(issue float64, id string, targets []Key) []Key {
	m := d.State.Meta[id]
	if !validGateDirection(m.Direction) {
		return targets
	}
	origin, originKnown := ST[d.names[m.Origin]]
	dest, destKnown := ST[d.names[m.Destination]]
	sign := 1.0
	if m.Direction == "N" {
		sign = -1
	}
	// Contradictory metadata cannot establish a route bound.
	if originKnown && destKnown && (dest-origin)*sign <= 0 {
		return targets
	}
	const endpointMargin = .25 // km; don't infer clearance from an adjacent platform
	// A real station stamp contradicting the endpoint takes precedence over
	// static metadata. Only evidence already available at this issue counts.
	for k, stamps := range d.State.Stamps[id] {
		km, known := ST[k.Code]
		if !known {
			continue
		}
		for _, stamp := range stamps {
			if stamp.At > issue || stamp.Time <= 0 || stamp.Time > issue {
				continue
			}
			if originKnown && (origin-km)*sign > endpointMargin {
				originKnown = false
			}
			if destKnown && (km-dest)*sign > endpointMargin {
				destKnown = false
			}
		}
	}

	var out []Key
	for i, target := range targets {
		km, known := CX[target.Event]
		excluded := target.Code == "cx" && known &&
			((originKnown && (origin-km)*sign > endpointMargin) ||
				(destKnown && (km-dest)*sign > endpointMargin))
		if excluded {
			if out == nil {
				out = append(make([]Key, 0, len(targets)), targets[:i]...)
			}
		} else if out != nil {
			out = append(out, target)
		}
	}
	if out != nil {
		return out
	}
	return targets
}
