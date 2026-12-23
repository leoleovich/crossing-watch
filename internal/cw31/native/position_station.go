package native

import "math"

// The operator's independent position feed often reports station-coded
// coordinates. They corroborate the last reported station, not an actual
// train passage, GPS location or barrier observation.
var reportedStationCodes = map[[2]int]string{
	{532951, -61350}: "DLERY", {532954, -61521}: "SHILL", {532991, -61651}: "SEAPT",
	{533027, -61783}: "BROCK", {533099, -61950}: "BTSTN", {533206, -62111}: "SIDNY",
	{533281, -62212}: "SMONT", {533347, -62298}: "LDWNE", {533397, -62377}: "GCDK",
	{533433, -62483}: "PERSE", {533470, -62542}: "TARA", {533531, -62459}: "CNLLY",
}

func reportedStation(t Train) string {
	if !finite(t.ReportedLat) || !finite(t.ReportedLon) {
		return ""
	}
	return reportedStationCodes[[2]int{int(math.Round(t.ReportedLat * 10000)), int(math.Round(t.ReportedLon * 10000))}]
}
