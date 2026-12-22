package native

const (
	gateMinOpen    = 20.0
	gateMinLead    = 60.0
	gateMaxLead    = 420.0
	gateMinHeadway = 120.0
	gateMaxPasses  = 8
	gateGrowthEps  = 1e-9
	gateSettleEps  = 1e-6
	// gateNarrowSpread is the widest passage spread (one standard deviation, s) at which a
	// narrow opposing miss still counts as one closure; see fitGateCycles.
	gateNarrowSpread = 40.0
)

type gateParams struct {
	lead, release, gap, maxHold, reopen, recloseLead float64
	triggerN, triggerS                               float64
}

func crossingGateParams(cx string, over map[string]map[string]float64) gateParams {
	p := crossingProfileFor(cx).gate
	o, ok := over[cx]
	if !ok {
		o = over["*"]
	}
	for k, v := range o {
		switch k {
		case "lead":
			p.lead = v
		case "release":
			p.release = v
		case "gap":
			p.gap = v
		case "tmax":
			p.maxHold = v
		case "reopen":
			p.reopen = v
		case "reclose_lead":
			p.recloseLead = v
		case "trig_N":
			p.triggerN = v
		case "trig_S":
			p.triggerS = v
		}
	}
	return p
}

type GateWindow struct {
	Start, End  float64
	IDs         []string
	Unsupported bool
	Reason      string // why an unsupported span is withheld (diagnostics only)
}
