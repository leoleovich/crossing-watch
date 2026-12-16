package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const movementFixture = `<ArrayOfObjTrainMovements xmlns="urn:local-fixture">
 <objTrainMovements><TrainCode>PTEST </TrainCode><TrainOrigin>North &amp; West</TrainOrigin><LocationCode>LDWNE</LocationCode><LocationFullName>South stop</LocationFullName><LocationOrder>2</LocationOrder><ScheduledArrival>00:15:00</ScheduledArrival><ScheduledDeparture>00:00:00</ScheduledDeparture><Arrival>00:15:11</Arrival><Departure>00:00:00</Departure></objTrainMovements>
 <objTrainMovements><TrainCode>PTEST </TrainCode><TrainOrigin>North &amp; West</TrainOrigin><LocationCode>PERSE</LocationCode><LocationFullName>North stop</LocationFullName><LocationOrder>1</LocationOrder><ScheduledArrival>00:00:00</ScheduledArrival><ScheduledDeparture>23:50:00</ScheduledDeparture><Arrival>00:00:00</Arrival><Departure>23:50:05</Departure></objTrainMovements>
 </ArrayOfObjTrainMovements>`

const emptyFixture = `<ArrayOfObjTrainMovements />`

func archive(t *testing.T, paths []string, zipped bool) io.Reader {
	t.Helper()
	var buf bytes.Buffer
	var w io.Writer = &buf
	var gz *gzip.Writer
	if zipped {
		gz = gzip.NewWriter(w)
		w = gz
	}
	tw := tar.NewWriter(w)
	for _, p := range paths {
		s := movementFixture
		if strings.HasSuffix(p, "empty.xml") {
			s = emptyFixture
		}
		if err := tw.WriteHeader(&tar.Header{Name: p, Size: int64(len(s)), Mode: 0644}); err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(tw, s); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if gz != nil {
		if err := gz.Close(); err != nil {
			t.Fatal(err)
		}
	}
	return &buf
}

func TestArchiveIsDeterministicAndReusesTemplates(t *testing.T) {
	names := []string{
		"archive/2026-01-01/PTEST.xml",
		"archive/2026-01-01/empty.xml",
		"archive/2026-01-02/PTEST.xml",
		"archive/2026-01-02/empty.xml",
		"archive/2026-01-03/PTEST.xml", // strict cutoff
		"archive/2026-01-03/empty.xml",
		"archive/2025-12-31/PTEST.xml", // incomplete service date
	}
	pack := func(zipped bool) []byte {
		c, err := newCollector("2026-01-03")
		if err != nil {
			t.Fatal(err)
		}
		if err := readArchive(archive(t, names, zipped), c); err != nil {
			t.Fatal(err)
		}
		var buf bytes.Buffer
		if err := c.serialize(&buf, 2, 2); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}
	a := pack(false)
	slices.Reverse(names)
	b := pack(true)
	if !bytes.Equal(a, b) {
		t.Fatal("tar order or archive encoding changed the seed")
	}
	gz, err := gzip.NewReader(bytes.NewReader(a))
	if err != nil {
		t.Fatal(err)
	}
	defer gz.Close()
	var p struct {
		Days      map[string][]json.RawMessage
		Templates []json.RawMessage
		Names     map[string]string
	}
	if err := json.NewDecoder(gz).Decode(&p); err != nil {
		t.Fatal(err)
	}
	if len(p.Days) != 2 || len(p.Templates) != 1 || len(p.Days["2026-01-01"]) != 1 || len(p.Days["2026-01-02"]) != 1 {
		t.Fatalf("unexpected seed dimensions: %+v", p)
	}
	if got, want := string(p.Templates[0]), `["PTEST","S","North & West",[["PERSE",0,85800],["LDWNE",87300,0]]]`; got != want {
		t.Fatalf("template=%s want %s", got, want)
	}
	if got, want := string(p.Days["2026-01-01"][0]), `[0,[null,5,11,null]]`; got != want {
		t.Fatalf("relative movement row=%s want %s", got, want)
	}
	if p.Names["South stop"] != "LDWNE" {
		t.Fatalf("missing alias: %v", p.Names)
	}
}

func TestFailedRebuildLeavesExistingSeed(t *testing.T) {
	out := filepath.Join(t.TempDir(), "history.json.gz")
	if err := os.WriteFile(out, []byte("previous seed"), 0600); err != nil {
		t.Fatal(err)
	}
	err := run([]string{"-", "2026-01-03", out}, archive(t, []string{"2026-01-01/PTEST.xml"}, false))
	if err == nil || !strings.Contains(err.Error(), "too few complete service dates") {
		t.Fatalf("unexpected error %v", err)
	}
	raw, readErr := os.ReadFile(out)
	if readErr != nil || string(raw) != "previous seed" {
		t.Fatalf("existing seed changed: %s %v", raw, readErr)
	}
}

func TestMalformedInputRejection(t *testing.T) {
	for _, in := range []string{"broken", "\xfd7zXZ\x00"} {
		c, _ := newCollector("2026-01-03")
		if err := readArchive(strings.NewReader(in), c); err == nil {
			t.Fatalf("accepted %q", in)
		}
	}
	c, _ := newCollector("2026-01-03")
	if err := c.add("2026-01-01/PTEST.xml", strings.NewReader("<broken>")); err == nil {
		t.Fatal("accepted malformed XML")
	}
}
