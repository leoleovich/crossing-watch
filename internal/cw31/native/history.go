package native

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"time"
)

//go:embed history.json.gz
var embeddedHistory []byte

//go:embed params.json
var embeddedParams []byte

type HistoricalTrain struct {
	ID, Code, Direction, Origin string
	Stops                       []HistoricalStop
}
type HistoricalStop struct {
	Code                                       string
	ScheduledA, ScheduledD, Arrival, Departure float64
}

type History struct {
	Dates     []string
	Names     map[string]string
	templates []seedTemplate
	days      map[string][]seedRow
}

type seedTemplate struct {
	code, direction, origin string
	stops                   []seedStop
}

type seedStop struct {
	code string
	a, d int32
}

const missingStamp = math.MinInt32

type offset int32

func (i *offset) UnmarshalJSON(p []byte) error {
	if bytes.Equal(p, []byte("null")) {
		*i = missingStamp
		return nil
	}
	v, err := strconv.ParseInt(string(p), 10, 32)
	*i = offset(v)
	return err
}

type seedRow struct {
	template int
	observed []offset
}

func decodeTuple(data []byte, fields ...any) error {
	var raw []json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	if len(raw) != len(fields) {
		return fmt.Errorf("history tuple has %d fields, expected %d", len(raw), len(fields))
	}
	for i, field := range fields {
		if err := json.Unmarshal(raw[i], field); err != nil {
			return err
		}
	}
	return nil
}

func (r *seedRow) UnmarshalJSON(b []byte) error {
	return decodeTuple(b, &r.template, &r.observed)
}
func (t *seedTemplate) UnmarshalJSON(b []byte) error {
	return decodeTuple(b, &t.code, &t.direction, &t.origin, &t.stops)
}
func (s *seedStop) UnmarshalJSON(b []byte) error {
	return decodeTuple(b, &s.code, &s.a, &s.d)
}

func loadHistory() (*History, error) {
	z, err := gzip.NewReader(bytes.NewReader(embeddedHistory))
	if err != nil {
		return nil, err
	}
	defer z.Close()
	var raw struct {
		Names     map[string]string
		Templates []seedTemplate
		Days      map[string][]seedRow
	}
	if err = json.NewDecoder(z).Decode(&raw); err != nil {
		return nil, fmt.Errorf("forecast history: %w", err)
	}
	if len(raw.Days) < 10 || len(raw.Templates) == 0 {
		return nil, fmt.Errorf("forecast history is incomplete")
	}
	return &History{Dates: orderedKeys(raw.Days), Names: raw.Names, templates: raw.Templates, days: raw.Days}, nil
}

func (h *History) Day(date string) ([]HistoricalTrain, error) {
	d, err := time.Parse("2006-01-02", date)
	if err != nil {
		return nil, err
	}
	z, tag := d.Unix(), d.Format("02 Jan 2006")
	out := make([]HistoricalTrain, 0, len(h.days[date]))
	for _, row := range h.days[date] {
		if row.template < 0 || row.template >= len(h.templates) {
			return nil, fmt.Errorf("invalid history template index %d", row.template)
		}
		t := h.templates[row.template]
		if len(row.observed) != len(t.stops)*2 {
			return nil, fmt.Errorf("invalid history stop count for template %d", row.template)
		}
		tr := HistoricalTrain{ID: t.code + "|" + tag, Code: t.code, Direction: t.direction, Origin: t.origin, Stops: make([]HistoricalStop, 0, len(t.stops))}
		for i, s := range t.stops {
			var a, d, at, dt int64
			if s.a != 0 {
				a = z + int64(s.a)
			}
			if s.d != 0 {
				d = z + int64(s.d)
			}
			ref := a
			if ref == 0 {
				ref = d
			}
			if ref == 0 {
				ref = z
			}
			if v := row.observed[2*i]; v != missingStamp {
				at = ref + int64(v)
			}
			if v := row.observed[2*i+1]; v != missingStamp {
				dt = ref + int64(v)
			}
			tr.Stops = append(tr.Stops, HistoricalStop{s.code, float64(a), float64(d), float64(at), float64(dt)})
		}
		out = append(out, tr)
	}
	return out, nil
}
