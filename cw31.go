package main

import (
	"bufio"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

//go:embed internal/cw31/runtime/*.py internal/cw31/runtime/*.json internal/cw31/runtime/history.xz
var cw31Files embed.FS

type cw31Request struct {
	UTCOffset int               `json:"utcOffset,omitempty"`
	Epoch     int64             `json:"epoch"`
	Available bool              `json:"available"`
	Trains    []TrainDiagnostic `json:"trains"`
	Routes    map[string][]Stop `json:"routes,omitempty"`
}

type cw31Response struct {
	Epoch     int64               `json:"epoch"`
	Available bool                `json:"available"`
	Windows   map[string][]Window `json:"windows"`
	Error     string              `json:"error"`
	Ready     bool                `json:"ready"`
}

type cw31Worker struct {
	dir    string
	python string
	cmd    *exec.Cmd
	in     io.WriteCloser
	out    *bufio.Scanner
}

// All calls belong to the polling goroutine after startup.
func newCW31(ctx context.Context) (*cw31Worker, error) {
	py, err := exec.LookPath("python3")
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "crossing-watch-cw31-")
	if err != nil {
		return nil, err
	}
	f := &cw31Worker{dir: dir, python: py}
	es, err := cw31Files.ReadDir("internal/cw31/runtime")
	if err != nil {
		f.close()
		return nil, err
	}
	for _, e := range es {
		b, err := cw31Files.ReadFile("internal/cw31/runtime/" + e.Name())
		if err == nil {
			err = os.WriteFile(filepath.Join(dir, e.Name()), b, 0600)
		}
		if err != nil {
			f.close()
			return nil, err
		}
	}
	if err = f.start(ctx); err != nil {
		f.close()
		return nil, err
	}
	return f, nil
}

func (f *cw31Worker) start(ctx context.Context) error {
	cmd := exec.Command(f.python, "-IB", filepath.Join(f.dir, "worker.py"))
	cmd.Dir = f.dir
	cmd.Env = []string{"LANG=C.UTF-8", "TZ=UTC"}
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		in.Close()
		return err
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		in.Close()
		return err
	}
	f.cmd, f.in, f.out = cmd, in, bufio.NewScanner(out)
	f.out.Buffer(make([]byte, 65536), 4<<20)
	r, err := f.exchange(ctx, nil)
	if err != nil {
		return err
	}
	if !r.Ready {
		f.stop()
		return errors.New("cw3.1 worker did not report readiness")
	}
	return nil
}

func (f *cw31Worker) stop() {
	if f.cmd != nil {
		f.in.Close()
		f.cmd.Process.Kill()
		f.cmd.Wait()
		f.cmd = nil
	}
}

func (f *cw31Worker) close() { f.stop(); os.RemoveAll(f.dir) }

func (f *cw31Worker) exchange(ctx context.Context, payload []byte) (cw31Response, error) {
	type result struct {
		r   cw31Response
		err error
	}
	ch := make(chan result, 1)
	in, out := f.in, f.out
	go func() {
		var v cw31Response
		if payload != nil {
			if _, err := in.Write(append(payload, '\n')); err != nil {
				ch <- result{v, err}
				return
			}
		}
		if !out.Scan() {
			err := out.Err()
			if err == nil {
				err = io.ErrUnexpectedEOF
			}
			ch <- result{v, err}
			return
		}
		err := json.Unmarshal(out.Bytes(), &v)
		ch <- result{v, err}
	}()
	select {
	case v := <-ch:
		if v.err != nil {
			f.stop()
		}
		return v.r, v.err
	case <-ctx.Done():
		f.stop()
		<-ch
		return cw31Response{}, ctx.Err()
	}
}

func (f *cw31Worker) predict(ctx context.Context, request cw31Request) (cw31Response, error) {
	request = cw31FilterCurrentOnlyGhosts(request)
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if f.cmd == nil {
		if err := f.start(ctx); err != nil {
			return cw31Response{}, err
		}
	}
	_, request.UTCOffset = time.Unix(request.Epoch, 0).In(dublin).Zone()
	b, err := json.Marshal(request)
	if err != nil {
		return cw31Response{}, err
	}
	v, err := f.exchange(ctx, b)
	if err != nil {
		return v, err
	}
	if v.Error != "" {
		return v, fmt.Errorf("cw3.1: %s", v.Error)
	}
	if v.Epoch != request.Epoch {
		f.stop()
		return v, errors.New("cw3.1 issue clock mismatch")
	}
	if err := validateCW31(v, request); err != nil {
		return v, err
	}
	return v, nil
}

func validateCW31(v cw31Response, req cw31Request) error {
	if !v.Available {
		return nil
	}
	if !req.Available || len(v.Windows) != len(crossings) {
		return errors.New("invalid cw3.1 availability")
	}
	byID := map[string]TrainDiagnostic{}
	for _, t := range req.Trains {
		byID[t.ID] = t
	}
	for _, c := range crossings {
		windows, ok := v.Windows[c.ID]
		if !ok {
			return fmt.Errorf("cw3.1 missing crossing %s", c.ID)
		}
		seen := map[string]bool{}
		var end int64
		previousUnavailable := false
		for i, w := range windows {
			members := w.Trains
			validCount := len(members) >= 1 && len(members) <= 2 && w.NominalCount == len(members) && len(w.CandidateTrains) == 0
			if w.GateForecastUnavailable {
				members = w.CandidateTrains
				validCount = len(members) >= 2 && len(w.Trains) == 0 && w.NominalCount == 0 && w.EstimatedBreakBefore == 0
			}
			gap := w.Start - end
			if (i > 0 && gap < 20) || w.Start >= w.End || w.End <= req.Epoch || !validCount ||
				(w.EstimatedBreakBefore != 0 && (i == 0 || previousUnavailable || gap != w.EstimatedBreakBefore || gap < 20 || gap > 60)) {
				return fmt.Errorf("invalid cw3.1 window at %s", c.ID)
			}
			for _, t := range members {
				known, ok := byID[t.ID]
				if seen[t.ID] || !ok || known.Direction != t.Direction {
					return fmt.Errorf("invalid cw3.1 train at %s", c.ID)
				}
				seen[t.ID] = true
			}
			if !w.GateForecastUnavailable && len(w.Trains) == 2 {
				a, b := w.Trains[0].Direction, w.Trains[1].Direction
				if !((a == "N" && b == "S") || (a == "S" && b == "N")) {
					return fmt.Errorf("invalid cw3.1 cycle direction at %s", c.ID)
				}
			}
			end, previousUnavailable = w.End, w.GateForecastUnavailable
		}
	}
	return nil
}
