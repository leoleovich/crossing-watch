package native

import "strings"

type closingKey struct{ crossing, direction string }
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

// Evidence is a timing estimate, not a physical barrier observation.
var closingPolicies = map[closingKey][]closingPolicy{
	{"sandymount", "N"}: {{marker: closingMarker{key: Key{"SIDNY", "D"}, offset: -15}, lookahead: 600, previousGap: 60, followingGap: 60, maxAdvance: 25, maxDelay: 25, minPassageLead: 60, kindFamily: true, trainKind: "DART"}},
	{"sandymount", "S"}: {{marker: closingMarker{key: Key{"LDWNE", "A"}, boardStatus: "Departed Grand Canal Dock", boardMaxAge: 45}, lookahead: 180, maxAdvance: 30, futureOnly: true, trainKind: "DART"}},
	{"sydney", "S"}:     {{marker: closingMarker{key: Key{"SMONT", "D"}, offset: 10}, lookahead: 300, previousGap: 60, maxDelay: 90, minPassageLead: 60, earlyPassageBuffer: 10, kindFamily: true, trainKind: "DART"}},
}
var closingCrossings = func() []string {
	seen := make(map[string]bool)
	for k := range closingPolicies {
		seen[k.crossing] = true
	}
	return orderedKeys(seen)
}()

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

func closingPolicyFor(cx, direction, kind string) (closingPolicy, bool) {
	for _, rule := range closingPolicies[closingKey{cx, direction}] {
		if rule.matchesKind(kind) {
			return rule, true
		}
	}
	return closingPolicy{}, false
}
