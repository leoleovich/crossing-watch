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
	// A provider coordinate may be exactly on a four-decimal rounding
	// boundary (including a negative longitude). Consider both touching
	// cells without increasing the half-cell tolerance. Accept only one
	// unambiguous station code; this is not a GPS proximity match.
	lat, lon := t.ReportedLat*10000, t.ReportedLon*10000
	if math.Abs(t.ReportedLat) > 90 || math.Abs(t.ReportedLon) > 180 {
		return ""
	}
	const halfCell = 0.500000001 // numerical tolerance for decimal ties
	found := ""
	for _, x := range [2]int{int(math.Floor(lat)), int(math.Ceil(lat))} {
		if math.Abs(lat-float64(x)) > halfCell {
			continue
		}
		for _, y := range [2]int{int(math.Floor(lon)), int(math.Ceil(lon))} {
			if math.Abs(lon-float64(y)) > halfCell {
				continue
			}
			code := reportedStationCodes[[2]int{x, y}]
			if code == "" {
				continue
			}
			if found != "" && found != code {
				return ""
			}
			found = code
		}
	}
	return found
}
