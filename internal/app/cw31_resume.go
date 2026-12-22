package app

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
)

// Forecast restart state contains only public operator train evidence and
// forecast model internals. No HTTP request, visitor, or closure report data.
const maxForecastResume = (16 << 20) + 128

type forecastResume struct {
	path, build string
	attempted   bool
}

// Opt in only through a dedicated service-owned state directory or explicit
// path. A normal test process never writes restart state.
func (f *cw31Engine) configureResume() {
	path := os.Getenv("CW_STATE_FILE")
	if path == "" {
		// systemd StateDirectory may be a colon-separated list; prefer only
		// the first configured directory, never an arbitrary cache path.
		dir, _, _ := strings.Cut(os.Getenv("STATE_DIRECTORY"), ":")
		if dir != "" {
			path = filepath.Join(dir, "cw31-resume.gob")
		}
	}
	exe, err := os.Executable()
	if err != nil {
		return
	}
	if path == "" {
		path = defaultForecastResumePath(exe)
	}
	if path == "" || !filepath.IsAbs(path) {
		return
	}
	file, err := os.Open(exe)
	if err != nil {
		return
	}
	defer file.Close()
	h := sha256.New()
	if _, err = io.Copy(h, file); err != nil {
		return
	}
	f.resume = forecastResume{path: path, build: hex.EncodeToString(h.Sum(nil))}
}

func (f *cw31Engine) tryResume(epoch int64, offset int) bool {
	r := &f.resume
	if r.path == "" || r.attempted {
		return false
	}
	r.attempted = true
	// State is private to the service. Refuse symlinks/non-regular files and
	// unsafe permissions; never attempt to recover another user's files.
	info, err := os.Lstat(r.path)
	if errors.Is(err, os.ErrNotExist) {
		return false
	}
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > maxForecastResume {
		return false
	}
	file, err := os.Open(r.path)
	if err != nil {
		return false
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxForecastResume+1))
	if err != nil || len(data) > maxForecastResume {
		return false
	}
	header, payload, ok := bytes.Cut(data, []byte("\n"))
	if !ok {
		return false
	}
	if string(header) == r.build {
		err = f.model.RestoreResume(payload, epoch, offset)
	} else {
		// A compatible checkpoint from a different executable may contain
		// useful observation history, but its derived predictions are not
		// evidence. Recompute the current model from operator evidence only.
		digest, hexErr := hex.DecodeString(string(header))
		if hexErr != nil || len(digest) != sha256.Size {
			return false
		}
		err = f.model.RestoreObservedResume(payload, epoch, offset)
	}
	if err != nil {
		log.Printf("Ignoring unusable forecast restart cache: %v", err)
		return false
	}
	return true
}

func (f *cw31Engine) saveResume(epoch int64) error {
	r := f.resume
	if r.path == "" {
		return nil
	}
	payload, err := f.model.MarshalResume(epoch)
	if err != nil || len(payload) == 0 {
		return err
	}
	// The existing state directory is owned by the service; do not make a
	// directory outside it or modify permissions of arbitrary paths.
	file, err := os.CreateTemp(filepath.Dir(r.path), ".cw31-resume-*")
	if err != nil {
		return err
	}
	name := file.Name()
	defer os.Remove(name)
	if _, err = io.WriteString(file, r.build+"\n"); err == nil {
		_, err = file.Write(payload)
	}
	closeErr := file.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(name, r.path)
}
