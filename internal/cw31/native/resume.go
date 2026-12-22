package native

import (
	"bytes"
	"encoding/gob"
	"errors"
	"time"
)

// ResumeCheckpoint contains public operator train evidence only. The historic
// reference model is rebuilt from the embedded archive instead of serialized.
type ResumeCheckpoint struct {
	Format    int
	Epoch     int64
	Date      string
	Offset    int
	State     *State
	Routes    map[string]Route
	Cancelled map[string]int64
	Priors    resumePriors
}

const ResumeFormat = 1
const maxResumeBytes = 16 << 20

func (e *Engine) MarshalResume(epoch int64) ([]byte, error) {
	if e.day == nil || e.day.State == nil || len(e.day.State.Boards) == 0 {
		return nil, nil
	}
	last := e.day.State.Boards[len(e.day.State.Boards)-1].At
	if last != float64(epoch)+float64(e.offset) {
		return nil, errors.New("resume clock does not match last ingested poll")
	}
	s := ResumeCheckpoint{ResumeFormat, epoch, e.date, e.offset, e.day.State, e.day.Routes, e.dropout.cancelled, e.resumePriors()}
	var b bytes.Buffer
	if err := gob.NewEncoder(&b).Encode(s); err != nil {
		return nil, err
	}
	if b.Len() > maxResumeBytes {
		return nil, errors.New("resume state exceeds bound")
	}
	return b.Bytes(), nil
}

// RestoreResume never returns or serves a saved forecast. Current feed polling
// still must succeed. Invalid, stale or cross-day data simply cannot restore.
func (e *Engine) RestoreResume(data []byte, now int64, offset int) error {
	return e.restoreResume(data, now, offset, true)
}

// Restore only source evidence when a different build produced the cache.
// Current-version routes and prior-free gate solving avoid old model decisions.
func (e *Engine) RestoreObservedResume(data []byte, now int64, offset int) error {
	return e.restoreResume(data, now, offset, false)
}

func (e *Engine) restoreResume(data []byte, now int64, offset int, includeForecastPriors bool) error {
	if len(data) == 0 || len(data) > maxResumeBytes {
		return errors.New("invalid resume size")
	}
	var s ResumeCheckpoint
	if err := gob.NewDecoder(bytes.NewReader(data)).Decode(&s); err != nil {
		return err
	}
	if s.Format != ResumeFormat || s.State == nil || now <= s.Epoch || now-s.Epoch > 300 || s.Offset != offset ||
		s.Date != time.Unix(now+int64(offset), 0).UTC().Format(time.DateOnly) {
		return errors.New("resume state expired or incompatible")
	}
	if len(s.State.Boards) == 0 || s.State.Boards[len(s.State.Boards)-1].At != float64(s.Epoch)+float64(s.Offset) {
		return errors.New("resume clock mismatch")
	}
	for i, b := range s.State.Boards {
		if i > 0 && b.At <= s.State.Boards[i-1].At {
			return errors.New("resume polls not chronological")
		}
	}
	day, err := NewDay(s.Date, e.history, s.State)
	if err != nil {
		return err
	}
	if includeForecastPriors && len(s.Routes) > 0 {
		day.Routes = s.Routes
	}
	e.date, e.offset, e.day = s.Date, s.Offset, day
	e.dropout = dropoutState{cancelled: s.Cancelled}
	e.closingPrior = nil
	e.groupingPrior = groupingHistory{}
	e.narrowPrior = narrowHistory{}
	if includeForecastPriors {
		e.restorePriors(s.Priors)
	}
	return nil
}
