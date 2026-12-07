package main

// Keep only a small rolling history per future station event, in memory. Both
// estimates are issued together; actual events are never included as forecasts.
type PredictionSample struct{ Issued, Model, Baseline int64 }

const maxPredictionSamples = 80
const predictionRetention = 2400

func recordPrediction(v []PredictionSample, s PredictionSample) []PredictionSample {
	for len(v) > 0 && s.Issued-v[0].Issued > predictionRetention {
		v = v[1:]
	}
	if len(v) > 0 && v[len(v)-1].Issued >= s.Issued {
		return v
	}
	if len(v) >= maxPredictionSamples {
		v = v[1:]
	}
	return append(v, s)
}

type horizonTotal struct{ count, modelAbs, baseAbs, modelSigned, baseSigned int64 }
type HorizonMetric struct {
	LeadSeconds  int64   `json:"leadSeconds"`
	Count        int64   `json:"count"`
	ModelMAE     float64 `json:"modelMAESeconds"`
	BaselineMAE  float64 `json:"baselineMAESeconds"`
	ModelBias    float64 `json:"modelBiasSeconds"`
	BaselineBias float64 `json:"baselineBiasSeconds"`
}

var validationHorizons = []int64{60, 180, 300, 600, 1200}

// A real DART delay can be long, but an expectation displaced by over a
// full day from its issue time is not a valid same-service-day timestamp.
func validPredictionPair(s PredictionSample) bool {
	const day = int64(24 * 60 * 60)
	return s.Issued > 0 && s.Model > 0 && s.Baseline > 0 &&
		s.Model >= s.Issued-day && s.Model <= s.Issued+day &&
		s.Baseline >= s.Issued-day && s.Baseline <= s.Issued+day
}

// Compare paired forecasts at or before the same actual-event-relative cutoff.
// A 120s maximum observation gap accommodates polling jitter but rejects old
// predictions. The aggregate uses the latest pre-event pair (not an arbitrary
// earliest 20-minute prediction). Positive bias means too late.
func (t *Tracker) score(samples []PredictionSample, actual int64) {
	for i := len(samples) - 1; i >= 0; i-- {
		s := samples[i]
		if s.Issued >= actual || !validPredictionPair(s) {
			continue
		}
		if actual-s.Issued <= 120 {
			t.Stats.Validated++
			t.errorSum += abs64(s.Model - actual)
			t.baselineErrorSum += abs64(s.Baseline - actual)
		}
		break
	}
	for _, h := range validationHorizons {
		for i := len(samples) - 1; i >= 0; i-- {
			s := samples[i]
			if s.Issued > actual-h || !validPredictionPair(s) {
				continue
			}
			if actual-h-s.Issued > 120 {
				break
			}
			v := t.HorizonTotals[h]
			if v == nil {
				v = &horizonTotal{}
				t.HorizonTotals[h] = v
			}
			v.count++
			v.modelAbs += abs64(s.Model - actual)
			v.baseAbs += abs64(s.Baseline - actual)
			v.modelSigned += s.Model - actual
			v.baseSigned += s.Baseline - actual
			break
		}
	}
}
func (t *Tracker) horizonMetrics() []HorizonMetric {
	out := make([]HorizonMetric, 0, len(validationHorizons))
	for _, h := range validationHorizons {
		m := HorizonMetric{LeadSeconds: h}
		if v := t.HorizonTotals[h]; v != nil && v.count > 0 {
			n := float64(v.count)
			m.Count = v.count
			m.ModelMAE = float64(v.modelAbs) / n
			m.BaselineMAE = float64(v.baseAbs) / n
			m.ModelBias = float64(v.modelSigned) / n
			m.BaselineBias = float64(v.baseSigned) / n
		}
		out = append(out, m)
	}
	return out
}
