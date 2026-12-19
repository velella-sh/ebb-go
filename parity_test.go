package ebb

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

type sample struct {
	ID       string
	Query    struct{ PURL, Version string }
	Expected struct {
		Status, Event, Deadline string
		MatchedRuleIds          []string
	}
}

func TestScale(t *testing.T) {
	dir := os.Getenv("EBB_SCALE_DIR")
	if dir == "" {
		t.Skip("set EBB_SCALE_DIR to conformance/profiles/scale")
	}
	var profile struct {
		Profile string
		Rules   int
		Vectors []sample
	}
	raw, err := os.ReadFile(filepath.Join(dir, "vectors.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(raw, &profile); err != nil {
		t.Fatal(err)
	}
	if profile.Profile != "ebb.scale.v1" || profile.Rules != 100000 || len(profile.Vectors) != 1000 {
		t.Fatal("unexpected scale profile")
	}
	paths, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	checker, err := NewChecker()
	if err != nil {
		t.Fatal(err)
	}
	count, total := 0, int64(0)
	for _, path := range paths {
		if filepath.Base(path) == "vectors.json" {
			continue
		}
		f, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		registry, err := LoadRegistry(f)
		size, _ := f.Seek(0, 1)
		f.Close()
		if err != nil {
			t.Fatal(path, err)
		}
		if err := WithRegistry(registry)(checker); err != nil {
			t.Fatal(path, err)
		}
		count += len(registry.Rules)
		total += size
	}
	if count != profile.Rules {
		t.Fatalf("loaded %d rules", count)
	}
	t.Logf("load and index %d bytes: %v", total, time.Since(start))
	compareSamples(t, checker, profile.Vectors)
}

func TestPublishedData(t *testing.T) {
	path := os.Getenv("EBB_VERIFIED_BUNDLE")
	if path == "" {
		t.Skip("requires verified release and CLI samples")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	bundle, err := LoadBundle(bytes.NewReader(raw), fmt.Sprintf("%x", sha256.Sum256(raw)))
	if err != nil {
		t.Fatal(err)
	}
	checker, err := NewChecker(WithBundle(bundle))
	if err != nil {
		t.Fatal(err)
	}
	samples, err := os.ReadFile(path + ".samples")
	if err != nil {
		t.Fatal(err)
	}
	var queries []sample
	if err = json.Unmarshal(samples, &queries); err != nil {
		t.Fatal(err)
	}
	compareSamples(t, checker, queries)
}

func compareSamples(t *testing.T, c *Checker, samples []sample) {
	if len(samples) == 0 {
		t.Fatal("no samples")
	}
	start := time.Now()
	for _, s := range samples {
		r, err := c.Check(s.Query.PURL, s.Query.Version)
		if err != nil {
			t.Errorf("%s: %v", s.ID, err)
			continue
		}
		var ids []string
		var date string
		for _, m := range r.Matches {
			ids = append(ids, m.ID)
		}
		if len(ids) > 0 {
			date = r.Matches[0].Deadline
		}
		status := string(r.Status)
		if r.Status == NotAffected {
			status = "no-match"
		}
		e := s.Expected
		if status != e.Status || r.Event != e.Event || date != e.Deadline || !slices.Equal(ids, e.MatchedRuleIds) {
			t.Errorf("%s: got %s %s %s %v, want %+v", s.ID, status, r.Event, date, ids, e)
		}
	}
	t.Logf("%d checks: %v", len(samples), time.Since(start))
}
