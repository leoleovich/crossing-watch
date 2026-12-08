package main

import (
	"math"
	"sort"
	"strings"
)

// Calibrate the 5–10 minute horizon against train passages inferred from
// observed stops, never against assumed barrier states. Learn from other
// services only after their downstream movement was received. Raw predictions
// train the calibrator so its own corrections cannot reinforce themselves.
type approachKey struct{ crossing, train string }
type approachResult struct {
	at        int64
	direction string
	residuals [2][]int64
}
type approachBias struct {
	pending   map[approachKey][]PredictionSample
	validated map[approachKey]int64
	trains    map[string]*approachResult
	totals    [2]horizonTotal
}

const (
	approachLookback = 3600
	approachFadeNear = 60
	approachFadeFar  = 930
)

var approachHorizons = [2]int64{300, 600}

const observedPassageBasis = "Passage inferred from observed stops"

func medianSigned(v []int64) float64 {
	v = append([]int64(nil), v...)
	sort.Slice(v, func(i, j int) bool { return v[i] < v[j] })
	if len(v) == 0 {
		return 0
	}
	return (float64(v[len(v)/2]) + float64(v[(len(v)-1)/2])) / 2
}

func (b *approachBias) observe(key approachKey, c Crossing, tr Train, now int64) {
	if tr.ID == "" || tr.ETA <= 0 || tr.ETA > now || !strings.HasPrefix(tr.Basis, observedPassageBasis) || b.validated[key] != 0 {
		return
	}
	b.validated[key] = now
	samples := b.pending[key]
	delete(b.pending, key)
	if len(samples) == 0 {
		return
	}
	for i, lead := range approachHorizons {
		cutoff := tr.ETA - c.Lead - lead
		for j := len(samples) - 1; j >= 0; j-- {
			p := samples[j]
			if p.Issued > cutoff {
				continue
			}
			if cutoff-p.Issued > 100 {
				break
			}
			delta := tr.ETA - p.Model
			if p.Baseline > 0 {
				v := &b.totals[i]
				v.count++
				v.modelAbs += abs64(p.Baseline - tr.ETA)
				v.baseAbs += abs64(delta)
				v.modelSigned += p.Baseline - tr.ETA
				v.baseSigned -= delta
			}
			if abs64(delta) > 600 {
				break
			}
			r := b.trains[tr.ID]
			if r == nil {
				r = &approachResult{direction: tr.Direction}
				b.trains[tr.ID] = r
			}
			r.at = now
			r.residuals[i] = append(r.residuals[i], delta)
			break
		}
	}
}

func (b *approachBias) bias(direction, excluded string, horizon int, now int64) float64 {
	type point struct {
		train string
		at    int64
		value float64
	}
	var recent []point
	for id, r := range b.trains {
		if id == excluded || r.at > now || now-r.at > approachLookback || len(r.residuals[horizon]) == 0 ||
			direction != "" && r.direction != direction {
			continue
		}
		recent = append(recent, point{id, r.at, medianSigned(r.residuals[horizon])})
	}
	sort.Slice(recent, func(i, j int) bool {
		if recent[i].at != recent[j].at {
			return recent[i].at > recent[j].at
		}
		return recent[i].train < recent[j].train
	})
	if len(recent) > 16 {
		recent = recent[:16]
	}
	if len(recent) < 4 {
		return 0
	}
	var values []int64
	for _, p := range recent {
		values = append(values, int64(math.Round(p.value)))
	}
	confidence := min(1.0, float64(len(recent)-3)/4)
	return max(-90.0, min(90.0, medianSigned(values))) * confidence
}

func approachCorrection(rawLead int64, five, ten float64) int64 {
	clamp := func(x float64) float64 { return max(0.0, min(1.0, x)) }
	alpha := clamp(float64(rawLead-300) / 300)
	fade := clamp(float64(rawLead-approachFadeNear)/150) * clamp(float64(approachFadeFar-rawLead)/210)
	return 5 * int64(math.Round(fade*((1-alpha)*five+alpha*ten)/5))
}

func (b *approachBias) apply(raw map[string][]Train, now int64, learn bool, progress map[string]crossingProgress) int {
	if b.pending == nil {
		b.pending = make(map[approachKey][]PredictionSample)
		b.validated = make(map[approachKey]int64)
		b.trains = make(map[string]*approachResult)
	}
	for key, ps := range b.pending {
		if len(ps) == 0 || now-ps[len(ps)-1].Issued > predictionRetention {
			delete(b.pending, key)
		}
	}
	for key, at := range b.validated {
		if now-at > approachLookback {
			delete(b.validated, key)
		}
	}
	for id, r := range b.trains {
		if now-r.at > approachLookback {
			delete(b.trains, id)
		}
	}
	if learn {
		for _, c := range crossings {
			for _, tr := range raw[c.ID] {
				b.observe(approachKey{c.ID, tr.ID}, c, tr, now)
			}
		}
	}
	adjusted := 0
	for _, c := range crossings {
		for i := range raw[c.ID] {
			tr := &raw[c.ID][i]
			if tr.ID == "" || tr.ETA <= now || strings.HasPrefix(tr.Basis, observedPassageBasis) {
				continue
			}
			key := approachKey{c.ID, tr.ID}
			rawETA := tr.ETA
			rawLead := rawETA - now - c.Lead
			// A recently reported approach inside the last short leg is
			// stronger evidence than the broad 5–10 minute correction.
			near := false
			if pos, ok := progress[tr.ID]; ok && pos.direction == tr.Direction {
				distance := along(c.Km, tr.Direction) - pos.position
				near = distance >= 0 && distance <= .8
			}
			if !near && rawLead > approachFadeNear && rawLead < approachFadeFar && (tr.Direction == "N" || tr.Direction == "S") {
				delta := approachCorrection(rawLead, b.bias(tr.Direction, tr.ID, 0, now), b.bias("", tr.ID, 1, now))
				if delta != 0 {
					tr.ETA += delta
					tr.Basis += " · calibrated approach time"
					adjusted++
				}
			}
			if learn && b.validated[key] == 0 && rawETA <= now+1200 {
				b.pending[key] = recordPrediction(b.pending[key], PredictionSample{Issued: now, Model: rawETA, Baseline: tr.ETA})
			}
		}
	}
	return adjusted
}

// A paired score based on later train movements, not observed gate states.
// Lead is measured before the comparison closure start (passage minus lead).
func (b *approachBias) metrics() []HorizonMetric {
	var out []HorizonMetric
	for i, lead := range approachHorizons {
		v := b.totals[i]
		if v.count == 0 {
			continue
		}
		n := float64(v.count)
		out = append(out, HorizonMetric{LeadSeconds: lead, Count: v.count,
			ModelMAE: float64(v.modelAbs) / n, BaselineMAE: float64(v.baseAbs) / n,
			ModelBias: float64(v.modelSigned) / n, BaselineBias: float64(v.baseSigned) / n})
	}
	return out
}

// Evaluate the longer-horizon correction on a private copy. It can be
// scored on real traffic without changing the user-facing forecast.
func (b *approachBias) evaluate(raw map[string][]Train, now int64, learn bool, progress map[string]crossingProgress) (int, []HorizonMetric) {
	candidate := make(map[string][]Train, len(raw))
	for id, trains := range raw {
		candidate[id] = append([]Train(nil), trains...)
	}
	n := b.apply(candidate, now, learn, progress)
	return n, b.metrics()
}
