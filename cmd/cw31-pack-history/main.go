// Command cw31-pack-history compacts local Irish Rail movement XML into the
// seed embedded in the native Crossing Watch forecaster. It never uses the
// network. Input: service-date directories, a tar or tar.gz, or tar on stdin.
//
//	go run ./cmd/cw31-pack-history API-RAW 2026-12-13 internal/cw31/history/history.json.gz
//
// For an existing tar.xz archive, decompress it before feeding the command:
//
//	xz -dc -- API-RAW.tar.xz | go run ./cmd/cw31-pack-history - 2026-12-13 internal/cw31/history/history.json.gz
package main

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	dateLayout = "2006-01-02"
	minFiles   = 470
	minDates   = 26
	maxXMLSize = 8 << 20
)

type movement struct {
	Code       string `xml:"TrainCode"`
	Origin     string `xml:"TrainOrigin"`
	Location   string `xml:"LocationCode"`
	Name       string `xml:"LocationFullName"`
	Order      int    `xml:"LocationOrder"`
	ScheduledA string `xml:"ScheduledArrival"`
	ScheduledD string `xml:"ScheduledDeparture"`
	Arrival    string `xml:"Arrival"`
	Departure  string `xml:"Departure"`
}

type codedName struct{ code, member string }
type trip struct {
	code, path string
	spec       []any
	observed   []*int64
}

type collector struct {
	cutoff string
	count  map[string]int
	trips  map[string]map[string]trip
	names  map[string]codedName
}

func newCollector(cutoff string) (*collector, error) {
	if _, err := time.Parse(dateLayout, cutoff); err != nil {
		return nil, fmt.Errorf("invalid exclusive cutoff date: %w", err)
	}
	return &collector{cutoff: cutoff, count: map[string]int{}, trips: map[string]map[string]trip{}, names: map[string]codedName{}}, nil
}

// timestamp matches the history format's midnight convention: a literal
// 00:00:00 or a missing string means the operator did not publish the time.
func timestamp(raw string, date, ref int64) (int64, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "00:00:00" {
		return 0, nil
	}
	fields := strings.Split(raw, ":")
	if len(fields) != 3 {
		return 0, fmt.Errorf("invalid movement time %q", raw)
	}
	h, err := strconv.Atoi(fields[0])
	if err != nil {
		return 0, fmt.Errorf("invalid movement time %q: %w", raw, err)
	}
	m, err := strconv.Atoi(fields[1])
	if err != nil {
		return 0, fmt.Errorf("invalid movement time %q: %w", raw, err)
	}
	s, err := strconv.Atoi(fields[2])
	if err != nil {
		return 0, fmt.Errorf("invalid movement time %q: %w", raw, err)
	}
	if h < 0 || m < 0 || m > 59 || s < 0 || s > 59 {
		return 0, fmt.Errorf("invalid movement time %q", raw)
	}
	t := date + int64(h)*3600 + int64(m)*60 + int64(s)
	if ref != 0 && t < ref-43200 {
		t += 86400
	}
	return t, nil
}

func offset(v, ref int64) *int64 {
	if v == 0 {
		return nil
	}
	d := v - ref
	return &d
}

func (c *collector) add(member string, input io.Reader) error {
	if !strings.HasSuffix(member, ".xml") {
		return nil
	}
	day := path.Base(path.Dir(member))
	dayDate, err := time.Parse(dateLayout, day)
	if err != nil {
		return fmt.Errorf("%s: want a YYYY-MM-DD parent directory: %w", member, err)
	}
	if day >= c.cutoff {
		return nil
	}
	c.count[day]++
	base := dayDate.Unix()
	buffer, err := io.ReadAll(io.LimitReader(input, maxXMLSize+1))
	if err != nil {
		return fmt.Errorf("%s: %w", member, err)
	}
	if len(buffer) > maxXMLSize {
		return fmt.Errorf("%s: movement XML exceeds %d bytes", member, maxXMLSize)
	}
	var m struct {
		Rows []movement `xml:"objTrainMovements"`
	}
	if err := xml.Unmarshal(buffer, &m); err != nil {
		return fmt.Errorf("%s: %w", member, err)
	}
	if len(m.Rows) == 0 {
		return nil
	}
	sort.SliceStable(m.Rows, func(i, j int) bool { return m.Rows[i].Order < m.Rows[j].Order })
	var ref int64
	for _, r := range m.Rows {
		ref, err = timestamp(r.ScheduledD, base, 0)
		if err != nil {
			return fmt.Errorf("%s: %w", member, err)
		}
		if ref == 0 {
			ref, err = timestamp(r.ScheduledA, base, 0)
			if err != nil {
				return fmt.Errorf("%s: %w", member, err)
			}
		}
		if ref != 0 {
			break
		}
	}
	var stops [][]any
	var observed []*int64
	first := map[string]int{}
	valid, actual := true, false
	for i, r := range m.Rows {
		loc, name := strings.TrimSpace(r.Location), strings.TrimSpace(r.Name)
		if loc == "" {
			valid = false
		} else if name != "" {
			if prev, ok := c.names[name]; !ok || member >= prev.member {
				c.names[name] = codedName{loc, member}
			}
		}
		if _, ok := first[loc]; !ok {
			first[loc] = i
		}
		read := func(s string) (int64, error) { return timestamp(s, base, ref) }
		sa, e := read(r.ScheduledA)
		if e != nil {
			return fmt.Errorf("%s: %w", member, e)
		}
		sd, e := read(r.ScheduledD)
		if e != nil {
			return fmt.Errorf("%s: %w", member, e)
		}
		aa, e := read(r.Arrival)
		if e != nil {
			return fmt.Errorf("%s: %w", member, e)
		}
		ad, e := read(r.Departure)
		if e != nil {
			return fmt.Errorf("%s: %w", member, e)
		}
		anchor := sa
		if anchor == 0 {
			anchor = sd
		}
		if anchor == 0 {
			anchor = base
		}
		observed = append(observed, offset(aa, anchor), offset(ad, anchor))
		var a, d int64
		if sa != 0 {
			a = sa - base
		}
		if sd != 0 {
			d = sd - base
		}
		stops = append(stops, []any{loc, a, d})
		actual = actual || aa != 0 || ad != 0
	}
	dir := ""
	for _, pair := range [][2]string{{"PERSE", "LDWNE"}, {"GCDK", "SMONT"}} {
		a, aok := first[pair[0]]
		b, bok := first[pair[1]]
		if !aok || !bok {
			continue
		}
		if a < b {
			dir = "S"
		} else {
			dir = "N"
		}
		break
	}
	code := strings.TrimSpace(m.Rows[0].Code)
	if !valid || !actual || dir == "" || code == "" {
		return nil
	}
	if c.trips[day] == nil {
		c.trips[day] = map[string]trip{}
	}
	if prev, ok := c.trips[day][code]; !ok || member >= prev.path {
		c.trips[day][code] = trip{code, member, []any{code, dir, strings.TrimSpace(m.Rows[0].Origin), stops}, observed}
	}
	return nil
}

func readDir(root string, c *collector) error {
	return filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.Type().IsRegular() || !strings.HasSuffix(p, ".xml") {
			return nil
		}
		rel, e := filepath.Rel(root, p)
		if e != nil {
			return e
		}
		f, e := os.Open(p)
		if e != nil {
			return e
		}
		defer f.Close()
		return c.add(filepath.ToSlash(rel), f)
	})
}

func readArchive(input io.Reader, c *collector) error {
	b := bufio.NewReader(input)
	sig, _ := b.Peek(6)
	var r io.Reader = b
	if len(sig) >= 6 && string(sig[:6]) == "\xfd7zXZ\x00" {
		return errors.New("tar.xz is compressed; pipe xz -dc into this command with source -")
	}
	var gz *gzip.Reader
	if len(sig) >= 2 && sig[0] == 0x1f && sig[1] == 0x8b {
		var err error
		gz, err = gzip.NewReader(b)
		if err != nil {
			return err
		}
		defer gz.Close()
		r = gz
	}
	t := tar.NewReader(r)
	seen := map[string]bool{}
	for {
		h, err := t.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		if h.Typeflag != tar.TypeReg && h.Typeflag != tar.TypeRegA {
			continue
		}
		if !strings.HasSuffix(h.Name, ".xml") {
			continue
		}
		member := path.Clean(h.Name)
		if seen[member] {
			return fmt.Errorf("duplicate archive member %q", member)
		}
		seen[member] = true
		if err := c.add(member, t); err != nil {
			return err
		}
	}
	if gz != nil {
		// Tar EOF does not guarantee that gzip CRC/length were verified.
		if _, err := io.Copy(io.Discard, gz); err != nil {
			return err
		}
	}
	return nil
}

type payload struct {
	Days      map[string][][]any `json:"days"`
	Names     map[string]string  `json:"names"`
	Templates [][]any            `json:"templates"`
}

func keys[V any](m map[string]V) []string {
	result := make([]string, 0, len(m))
	for k := range m {
		result = append(result, k)
	}
	sort.Strings(result)
	return result
}

func (c *collector) serialize(output io.Writer, fileFloor, dateFloor int) error {
	p := payload{Days: map[string][][]any{}, Names: map[string]string{}}
	for k, v := range c.names {
		p.Names[k] = v.code
	}
	lookup := map[string]int{}
	for _, day := range keys(c.trips) {
		if c.count[day] < fileFloor {
			continue
		}
		for _, code := range keys(c.trips[day]) {
			t := c.trips[day][code]
			spec, err := json.Marshal(t.spec)
			if err != nil {
				return err
			}
			i, ok := lookup[string(spec)]
			if !ok {
				i = len(p.Templates)
				lookup[string(spec)] = i
				p.Templates = append(p.Templates, t.spec)
			}
			p.Days[day] = append(p.Days[day], []any{i, t.observed})
		}
	}
	if len(p.Days) < dateFloor {
		return fmt.Errorf("too few complete service dates: got %d, need at least %d", len(p.Days), dateFloor)
	}
	z, err := gzip.NewWriterLevel(output, gzip.BestCompression)
	if err != nil {
		return err
	}
	e := json.NewEncoder(z)
	e.SetEscapeHTML(false)
	if err := e.Encode(p); err != nil {
		z.Close()
		return err
	}
	return z.Close()
}

// Write atomically so a missing date or a malformed archive cannot replace a
// valid existing model seed with a partial output.
func outputFile(filename string, c *collector) error {
	f, err := os.CreateTemp(filepath.Dir(filename), ".history-seed-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err := c.serialize(f, minFiles, minDates); err != nil {
		f.Close()
		return err
	}
	if err := f.Chmod(0644); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), filename)
}

func run(args []string, stdin io.Reader) error {
	if len(args) != 3 {
		return errors.New("usage: cw31-pack-history [API-RAW DIRECTORY | ARCHIVE.tar[.gz] | -] EXCLUSIVE-CUTOFF-YYYY-MM-DD OUTPUT.json.gz")
	}
	c, err := newCollector(args[1])
	if err != nil {
		return err
	}
	if args[0] == "-" {
		err = readArchive(stdin, c)
	} else {
		info, e := os.Stat(args[0])
		if e != nil {
			return e
		}
		if info.IsDir() {
			err = readDir(args[0], c)
		} else {
			input, e := os.Open(args[0])
			if e != nil {
				return e
			}
			defer input.Close()
			err = readArchive(input, c)
		}
	}
	if err != nil {
		return err
	}
	return outputFile(args[2], c)
}

func main() {
	if err := run(os.Args[1:], os.Stdin); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
