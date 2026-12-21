package app

import (
	"crossingwatch/internal/corridor"
)

type Crossing = corridor.Crossing

var crossings = corridor.Crossings()
var stations = corridor.Stations()

type Train struct {
	ID          string `json:"id"`
	Code        string `json:"code"`
	Direction   string `json:"direction"`
	Kind        string `json:"kind"`
	ETA         int64  `json:"eta"`
	Uncertainty int64  `json:"uncertainty"`
	Basis       string `json:"basis"`
	PassThrough bool   `json:"passThrough,omitempty"`
}
type Window struct {
	Start                   int64   `json:"start"`
	End                     int64   `json:"end"`
	Trains                  []Train `json:"trains"`
	NominalCount            int     `json:"nominalCount"`
	RiskStart               int64   `json:"riskStart"`
	RiskEnd                 int64   `json:"riskEnd"`
	EstimatedBreakBefore    int64   `json:"estimatedBreakBefore,omitempty"`
	GateForecastUnavailable bool    `json:"gateForecastUnavailable,omitempty"`
	CandidateTrains         []Train `json:"candidateTrains,omitempty"`
	UnavailableReason       string  `json:"unavailableReason,omitempty"`
}
type TimingHint struct {
	ID      string `json:"id"`
	Start   int64  `json:"start,omitempty"`
	End     int64  `json:"end,omitempty"`
	Station string `json:"station,omitempty"`
}
type Snapshot struct {
	ForecastModel       string                     `json:"forecastModel,omitempty"`
	ValidatedGateCycles bool                       `json:"validatedGateCycles,omitempty"`
	RecentClosures      map[string]closureEstimate `json:"recentClosures,omitempty"`
	Fetched             int64                      `json:"fetched"`
	Mode                string                     `json:"mode"`
	Boards              []string                   `json:"boards"`
	Errors              []string                   `json:"errors"`
	Crossings           []Crossing                 `json:"crossings"`
	Windows             map[string][]Window        `json:"windows"`
	Stats               TrackerStats               `json:"tracker"`
	Version             string                     `json:"version,omitempty"`
	CrossingConflicts   map[string][]string        `json:"crossingConflicts,omitempty"`
	TimingPending       map[string][]TimingHint    `json:"timingPending,omitempty"`
	Reasons             []Reason                   `json:"reasons,omitempty"`
}
