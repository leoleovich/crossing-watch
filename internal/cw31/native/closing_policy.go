package native

import "strings"

type closingMarker struct {
	key         Key
	boardStatus string
	boardMaxAge float64
	offset      float64
}
type closingPolicy struct {
	marker                                                     closingMarker
	lookahead, previousGap, followingGap, maxAdvance, maxDelay float64
	minPassageLead, earlyPassageBuffer                         float64
	futureOnly, kindFamily                                     bool
	trainKind                                                  string
}

func (p closingPolicy) matchesKind(kind string) bool {
	if strings.EqualFold(kind, p.trainKind) {
		return true
	}
	if !p.kindFamily || !strings.HasPrefix(strings.ToUpper(kind), strings.ToUpper(p.trainKind)) {
		return false
	}
	suffix := kind[len(p.trainKind):]
	if suffix == "" {
		return false
	}
	for _, r := range suffix {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func (p crossingProfile) closingPolicyFor(direction, kind string) (closingPolicy, bool) {
	for _, rule := range p.direction[direction].closing {
		if rule.matchesKind(kind) {
			return rule, true
		}
	}
	return closingPolicy{}, false
}
