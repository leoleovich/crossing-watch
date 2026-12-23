package native

// A retry may improve an unsupported active cycle or pairing, but must not
// take another supported listing off the serialized visible chart or turn it into
// an unsupported span elsewhere along the route.
func retryPreservesCoverage(issue float64, offset int, before, after map[string][]GateWindow) bool {
	const horizon = 30 * 60
	epoch := forecastWallSecond(issue, offset)
	for _, cx := range CrossingOrder {
		visible := func(rows []GateWindow) (map[string]bool, map[string]bool) {
			normal, unsupported := map[string]bool{}, map[string]bool{}
			for _, w := range rows {
				if !finite(w.Start) || !finite(w.End) || forecastWallSecond(w.End, offset) <= epoch || forecastWallSecond(w.Start, offset) >= epoch+horizon {
					continue
				}
				for _, id := range w.IDs {
					if w.Unsupported {
						unsupported[id] = true
					} else {
						normal[id] = true
					}
				}
			}
			return normal, unsupported
		}
		oldNormal, oldUnsupported := visible(before[cx])
		newNormal, newUnsupported := visible(after[cx])
		for id := range oldNormal {
			if !newNormal[id] {
				return false
			}
		}
		for id := range newUnsupported {
			if !oldUnsupported[id] {
				return false
			}
		}
	}
	return true
}

// A positive statistical delay correction is not evidence that an already
// active supported road closure can end sooner or become an open road.
// Only apply this extra guard to delay-only retries, not ordinary grouping.
func retryPreservesActiveRoad(issue float64, offset int, before, after map[string][]GateWindow) bool {
	epoch := forecastWallSecond(issue, offset)
	for _, cx := range CrossingOrder {
		for _, old := range before[cx] {
			if old.Unsupported || !finite(old.Start) || !finite(old.End) || forecastWallSecond(old.Start, offset) > epoch || forecastWallSecond(old.End, offset) <= epoch {
				continue
			}
			oldEnd := forecastWallSecond(old.End, offset)
			covered := false
			for _, w := range after[cx] {
				if !w.Unsupported && finite(w.Start) && finite(w.End) && forecastWallSecond(w.Start, offset) <= epoch && forecastWallSecond(w.End, offset) >= oldEnd {
					covered = true
					break
				}
			}
			if !covered {
				return false
			}
		}
	}
	return true
}
