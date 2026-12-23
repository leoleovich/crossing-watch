package native

import (
	"fmt"
	"math"
)

func forecastWallSecond(t float64, offset int) int64 {
	return int64(math.RoundToEven(t - float64(offset)))
}

func serializeForecast(epoch int64, offset int, raw map[string][]GateWindow, held map[string]map[string]float64,
	cross map[string]map[Key]Estimate, byID map[string]Train, passage func(id, cx string) (float64, bool)) (Result, error) {
	result := Result{Epoch: epoch}
	n := float64(epoch) + float64(offset)
	wall := func(t float64) int64 { return forecastWallSecond(t, offset) }
	out := make(map[string][]Window, len(CX))
	for _, cx := range CrossingOrder {
		windows := make([]Window, 0, len(raw[cx]))
		for _, w := range raw[cx] {
			if !finite(w.Start) || !finite(w.End) || w.End <= n || w.Start >= n+3600 {
				continue
			}
			a, b := wall(w.Start), wall(w.End)
			if b <= epoch {
				continue
			}
			v := Window{Start: a, End: b, Unavailable: w.Unsupported, Members: make([]Member, 0, len(w.IDs))}
			if w.Unsupported {
				v.UnavailableReason = w.Reason
			}
			for _, id := range w.IDs {
				t, ok := byID[id]
				if !ok {
					return result, fmt.Errorf("missing train for barrier member")
				}
				p, hasPrediction := cross[id][Key{Code: "cx", Event: cx}]
				eta, actual := passage(id, cx)
				if !actual {
					h, heldHere := held[cx][id]
					if heldHere {
						eta = h
					} else if hasPrediction {
						eta = p[0]
					} else {
						return result, fmt.Errorf("missing ETA for barrier member")
					}
				}
				if !finite(eta) || !finite(p[2]-p[1]) {
					return result, fmt.Errorf("invalid ETA or uncertainty for barrier member")
				}
				v.Members = append(v.Members, Member{ID: id, Code: t.Code, Direction: t.Direction, Kind: t.Kind, ETA: wall(eta), Uncertainty: int64(math.RoundToEven((p[2] - p[1]) / 2))})
			}
			if b <= a {
				return result, fmt.Errorf("nonpositive barrier interval")
			}
			if len(windows) > 0 {
				prev := windows[len(windows)-1]
				gap := a - prev.End
				if gap < 0 {
					return result, fmt.Errorf("overlapping barrier intervals")
				}
				if gap >= 20 && gap <= 60 && !v.Unavailable && !prev.Unavailable {
					v.EstimatedBreakBefore = gap
				}
			}
			windows = append(windows, v)
		}
		out[cx] = windows
	}
	result.Available, result.Windows = true, out
	return result, nil
}

func finite(x float64) bool { return !math.IsNaN(x) && !math.IsInf(x, 0) }
