package native

import "strings"

// The corridor owns geometry and order. The model owns timing policy.
// Every crossing uses the same solver, with optional directional evidence.
type crossingProfile struct {
	gate      gateParams
	headway   [2]float64 // north, south
	direction map[string]directionProfile
}

type directionProfile struct {
	trigger Key
	closing []closingPolicy
	rear    rearClearance
}

type rearClearance struct {
	marker                Key
	clearance             float64
	excludedServicePrefix string
}

func (r rearClearance) applies(id string) bool {
	return r.marker != (Key{}) && (r.excludedServicePrefix == "" || !strings.HasPrefix(id, r.excludedServicePrefix))
}

func baseGateParams(lead, release, triggerN, triggerS float64) gateParams {
	return gateParams{lead: lead, release: release, triggerN: triggerN, triggerS: triggerS,
		gap: -5, maxHold: 230, reopen: 30, recloseLead: 50}
}

var standardGateParams = baseGateParams(145, 25, 0, 0)

var crossingProfiles = map[string]crossingProfile{
	"lansdowne": {gate: baseGateParams(143.1, 22.8, 0, 5.5), headway: [2]float64{162, 174}, direction: map[string]directionProfile{
		"S": {trigger: Key{Code: "GCDK", Event: "A"}, rear: rearClearance{marker: Key{Code: "LDWNE", Event: "A"}, clearance: 45, excludedServicePrefix: "E"}},
	}},
	"serpentine": {gate: baseGateParams(142.6, 20.1, 25, 18.2), headway: [2]float64{188, 183}, direction: map[string]directionProfile{
		"N": {trigger: Key{Code: "SIDNY", Event: "D"}},
		"S": {trigger: Key{Code: "GCDK", Event: "D"}},
	}},
	"sandymount": {gate: standardGateParams, headway: [2]float64{210, 180}, direction: map[string]directionProfile{
		"N": {closing: []closingPolicy{{marker: closingMarker{key: Key{Code: "SIDNY", Event: "D"}, offset: -15},
			lookahead: 600, previousGap: 60, followingGap: 60, maxAdvance: 25, maxDelay: 25, minPassageLead: 60, kindFamily: true, trainKind: "DART"}}},
		"S": {closing: []closingPolicy{{marker: closingMarker{key: Key{Code: "LDWNE", Event: "A"}, boardStatus: "Departed Grand Canal Dock", boardMaxAge: 45},
			lookahead: 180, maxAdvance: 30, futureOnly: true, trainKind: "DART"}}},
	}},
	"sydney": {gate: standardGateParams, headway: [2]float64{198, 193}, direction: map[string]directionProfile{
		"S": {closing: []closingPolicy{{marker: closingMarker{key: Key{Code: "SMONT", Event: "D"}, offset: 10},
			lookahead: 300, previousGap: 60, maxDelay: 90, minPassageLead: 60, earlyPassageBuffer: 10, kindFamily: true, trainKind: "DART"}}},
	}},
	"merrion": {gate: standardGateParams, headway: [2]float64{224, 197}},
}

func crossingProfileFor(id string) crossingProfile {
	if p, ok := crossingProfiles[id]; ok {
		return p
	}
	return crossingProfile{gate: standardGateParams}
}

func gateTargetKeys() []Key {
	keys := make([]Key, 0, len(CrossingOrder)+3)
	for _, id := range CrossingOrder {
		keys = append(keys, Key{Code: "cx", Event: id})
	}
	seen := map[Key]bool{}
	for _, id := range CrossingOrder {
		for _, direction := range []string{"S", "N"} {
			if key, ok := gateTrigger(id, direction); ok && !seen[key] {
				keys = append(keys, key)
				seen[key] = true
			}
		}
	}
	return keys
}
