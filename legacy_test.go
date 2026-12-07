package main

// Legacy v0.4.1 estimator kept only for regression comparisons.
import (
	"math"
	"sort"
	"strings"
)

func stationPosition(name string) (float64, bool) {
	n := strings.TrimPrefix(norm(name), "dublin")
	for k, v := range map[string]string{"connolly": "CNLLY", "tarastreet": "TARA", "pearse": "PERSE", "grandcanaldock": "GCDK", "lansdowneroad": "LDWNE", "sandymount": "SMONT", "sydneyparade": "SIDNY", "booterstown": "BTSTN", "blackrock": "BROCK", "seapoint": "SEAPT", "salthill": "SHILL", "dunlaoghaire": "DLERY"} {
		if strings.HasPrefix(n, k) {
			return stations[v], true
		}
	}
	return 0, false
}
func estimate(rows []Row) map[string][]Train {
	g := map[string]map[string]Row{}
	for _, r := range rows {
		id := r.Code + "|" + r.Date
		if g[id] == nil {
			g[id] = map[string]Row{}
		}
		g[id][r.Station] = r
	}
	out := map[string][]Train{}
	for _, c := range crossings {
		out[c.ID] = []Train{}
	}
	for id, group := range g {
		rs := []Row{}
		for _, r := range group {
			rs = append(rs, r)
		}
		sort.Slice(rs, func(i, j int) bool { return stations[rs[i].Station] < stations[rs[j].Station] })
		a, b := rs[0], rs[len(rs)-1]
		dir := ""
		if len(rs) > 1 && math.Abs(float64(b.A-a.A)) > 30 {
			if b.A > a.A {
				dir = "S"
			} else {
				dir = "N"
			}
		} else {
			for _, r := range rs {
				d := strings.ToLower(r.Direction)
				v := ""
				if strings.HasPrefix(d, "north") {
					v = "N"
				}
				if strings.HasPrefix(d, "south") {
					v = "S"
				}
				if v != "" {
					if dir != "" && dir != v {
						dir = ""
						break
					}
					dir = v
				}
			}
		}
		if dir == "" && side(a.Origin) != side(a.Destination) {
			dir = side(a.Destination)
		}
		if dir == "" {
			continue
		}
		kind := a.Kind
		if kind == "" {
			kind = "Train"
		}
		for _, c := range crossings {
			var l, r *Row
			for i := range rs {
				p := stations[rs[i].Station]
				if p < c.Km {
					l = &rs[i]
				} else if p > c.Km && r == nil {
					r = &rs[i]
				}
			}
			var eta, unc int64
			basis := ""
			if l != nil && r != nil {
				p, q := stations[l.Station], stations[r.Station]
				start, end := l.D, r.A
				if dir == "N" {
					start, end = l.A, r.D
				}
				if (dir == "S" && end < start-60) || (dir == "N" && start < end-60) || math.Abs(float64(end-start)) > 3600 {
					continue
				}
				eta = int64(math.Round(float64(start) + float64(end-start)*(c.Km-p)/(q-p)))
				unc = 60
				basis = "Nearby station estimates"
				if q-p >= 2 {
					unc = 150
					basis = "Express interpolation"
				}
			} else { // extrapolate only if origin and destination straddle this particular crossing
				origin, okO := stationPosition(a.Origin)
				dest, okD := stationPosition(a.Destination)
				if !okO {
					if side(a.Origin) == "N" {
						origin = -1
						okO = true
					} else if side(a.Origin) == "S" {
						origin = 10
						okO = true
					}
				}
				if !okD {
					if side(a.Destination) == "N" {
						dest = -1
						okD = true
					} else if side(a.Destination) == "S" {
						dest = 10
						okD = true
					}
				}
				if !okO || !okD || !(math.Min(origin, dest) < c.Km && c.Km < math.Max(origin, dest)) {
					continue
				}
				near := a
				for _, x := range rs {
					if math.Abs(stations[x.Station]-c.Km) < math.Abs(stations[near.Station]-c.Km) {
						near = x
					}
				}
				dist := c.Km - stations[near.Station]
				if math.Abs(dist) > 3 {
					continue
				}
				fwd := dist > 0
				if dir == "N" {
					fwd = !fwd
				}
				if fwd {
					eta = near.D + int64(math.Abs(dist)*110)
				} else {
					eta = near.A - int64(math.Abs(dist)*110)
				}
				unc = 150
				basis = "Single station estimate"
			}
			out[c.ID] = append(out[c.ID], Train{id, a.Code, dir, kind, eta, unc, basis, false})
		}
	}
	return out
}
