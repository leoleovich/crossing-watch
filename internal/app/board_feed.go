package app

import (
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const api = "https://api.irishrail.ie/realtime/realtime.asmx/getStationDataByCodeXML"

type Board struct {
	XMLName xml.Name `xml:"ArrayOfObjStationData"`
	Rows    []Row    `xml:"objStationData"`
}
type Row struct {
	Code                 string `xml:"Traincode"`
	Date                 string `xml:"Traindate"`
	Direction            string `xml:"Direction"`
	Kind                 string `xml:"Traintype"`
	Origin               string `xml:"Origin"`
	Destination          string `xml:"Destination"`
	Arrival              string `xml:"Exparrival"`
	Departure            string `xml:"Expdepart"`
	Due                  string `xml:"Duein"`
	Status               string `xml:"Status"`
	ServerTime           string `xml:"Servertime"`
	Location             string `xml:"Locationtype"`
	LastLocation         string
	Late                 string
	Station              string `xml:"-"`
	A, D                 int64  `xml:"-"`
	FallbackA, FallbackD bool   `xml:"-"`
}

func clock(s string, ref time.Time) int64 {
	if s == "" || s == "-" || s == "00:00" || s == "00:00:00" {
		return 0
	}
	t, e := time.Parse("15:04:05", s)
	if e != nil {
		t, e = time.Parse("15:04", s)
	}
	if e != nil {
		return 0
	}
	ref = ref.In(dublin)
	best := time.Time{}
	for _, day := range []int{-1, 0, 1} {
		b := ref.AddDate(0, 0, day)
		v := time.Date(b.Year(), b.Month(), b.Day(), t.Hour(), t.Minute(), t.Second(), 0, dublin)
		if best.IsZero() || math.Abs(v.Sub(ref).Seconds()) < math.Abs(best.Sub(ref).Seconds()) {
			best = v
		}
	}
	return best.Unix()
}
func boardSourceTime(value string) time.Time {
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.999999999", "2006-01-02T15:04:05", "2006-01-02 15:04:05"} {
		if t, err := time.ParseInLocation(layout, value, dublin); err == nil {
			return t
		}
	}
	return time.Time{}
}

func parseBoard(data []byte, code string, now time.Time) ([]Row, error) {
	rows, _, err := parseBoardUpdates(data, code, now)
	return rows, err
}

func parseBoardUpdates(data []byte, code string, now time.Time) ([]Row, []string, error) {
	var b Board
	if e := xml.Unmarshal(data, &b); e != nil {
		return nil, nil, e
	}
	out := []Row{}
	var cancelled []string
	var newest time.Time
	for _, r := range b.Rows {
		if t := boardSourceTime(r.ServerTime); t.After(newest) {
			newest = t
		}
		if r.Code == "" {
			continue
		}
		if strings.Contains(strings.ToLower(r.Status), "cancel") {
			if strings.TrimSpace(r.Date) != "" && math.Abs(boardSourceTime(r.ServerTime).Sub(now).Seconds()) <= 180 {
				cancelled = append(cancelled, trainID(r.Code, r.Date, now.Unix()))
			}
			continue
		}
		due, e := strconv.Atoi(r.Due)
		ref := now
		if e == nil {
			ref = now.Add(time.Duration(due) * time.Minute)
		}
		r.A = clock(r.Arrival, ref)
		r.D = clock(r.Departure, ref)
		r.FallbackA = r.A == 0
		r.FallbackD = r.D == 0
		if r.A == 0 && r.D == 0 && e == nil {
			r.A = ref.Unix()
			r.D = r.A
		}
		if r.A == 0 {
			r.A = r.D
		}
		if r.D == 0 || r.D < r.A-60 || r.D-r.A > 900 {
			r.FallbackD = true
			r.D = r.A
		}
		if r.A == 0 {
			continue
		}
		r.Station = code
		out = append(out, r)
	}
	if !newest.IsZero() && math.Abs(newest.Sub(now).Seconds()) > 180 {
		return nil, nil, fmt.Errorf("stale feed timestamp")
	}
	return out, cancelled, nil
}
func norm(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, strings.ToLower(s))
}
func side(s string) string {
	n := strings.TrimPrefix(norm(s), "dublin")
	for _, p := range strings.Fields("sandymount sydneyparade booterstown blackrock seapoint salthill dunlaoghaire sandycove glenageary dalkey killiney shankill woodbrook bray greystones kilcoole wicklow rathdrum arklow gorey enniscorthy wexford rosslare") {
		if strings.HasPrefix(n, p) {
			return "S"
		}
	}
	for _, p := range strings.Fields("grandcanaldock pearse tarastreet connolly clontarf killester harmonstown raheny kilbarrack howth sutton bayside malahide portmarnock clongriffin drogheda dundalk balbriggan skerries rush donabate maynooth m3parkway hazelhatch newbridge portlaoise kildare dunboyne belfast") {
		if strings.HasPrefix(n, p) {
			return "N"
		}
	}
	return ""
}

var client = &http.Client{Timeout: 9 * time.Second}

func fetch(ctx context.Context, code string) ([]Row, []string, error) {
	req, e := http.NewRequestWithContext(ctx, "GET", api+"?StationCode="+url.QueryEscape(code), nil)
	if e != nil {
		return nil, nil, e
	}
	req.Header.Set("User-Agent", "CrossingWatch/0.5 personal journey planner")
	resp, e := client.Do(req)
	if e != nil {
		return nil, nil, e
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	data, e := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if e != nil {
		return nil, nil, e
	}
	return parseBoardUpdates(data, code, time.Now())
}

func (r *Row) UnmarshalXML(d *xml.Decoder, start xml.StartElement) error {
	for {
		tok, e := d.Token()
		if e != nil {
			return e
		}
		switch x := tok.(type) {
		case xml.StartElement:
			var v string
			if e = d.DecodeElement(&v, &x); e != nil {
				return e
			}
			v = strings.TrimSpace(v)
			switch strings.ToLower(x.Name.Local) {
			case "traincode":
				r.Code = v
			case "traindate":
				r.Date = v
			case "direction":
				r.Direction = v
			case "traintype":
				r.Kind = v
			case "origin":
				r.Origin = v
			case "destination":
				r.Destination = v
			case "exparrival":
				r.Arrival = v
			case "expdepart":
				r.Departure = v
			case "duein":
				r.Due = v
			case "status":
				r.Status = v
			case "servertime":
				r.ServerTime = v
			case "locationtype":
				r.Location = v
			case "lastlocation":
				r.LastLocation = v
			case "late":
				r.Late = v
			}
		case xml.EndElement:
			if x.Name == start.Name {
				return nil
			}
		}
	}
}
