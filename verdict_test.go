package ebb

import (
	"encoding/json"
	"fmt"
	"testing"
)

func verdictChecker(t *testing.T, rules ...string) *Checker {
	t.Helper()
	registry := &Registry{SchemaVersion: "ebb.registry.v2"}
	for i, rule := range rules {
		registry.Rules = append(registry.Rules, json.RawMessage(fmt.Sprintf(`{"id":"r%d","purl":"pkg:npm/a","title":"t",
			"summary":"s","severity":"low","sources":[{"title":"t","url":"https://example.com","accessedAt":"2026-01-01"}],%s}`, i, rule)))
	}
	checker, err := NewChecker(WithRegistry(registry), WithAliases(map[string]string{"pkg:npm/a": "pkg:npm/alias"}))
	if err != nil {
		t.Fatal(err)
	}
	return checker
}

func TestVerdict(t *testing.T) {
	const eol = `"vers":"vers:semver/>=2.0.0|<3.0.0","event":"end-of-life"`
	const extended = `"vers":"vers:semver/>=2.0.0|<3.0.0","event":"end-of-extended-support","deadline":"2030-01-01"`
	for _, tc := range []struct {
		name, purl, version string
		rules               []string
		want                Verdict
	}{
		{"matched", "pkg:npm/a", "v2.0.0+build", []string{eol}, VerdictEndOfLife},
		{"outside", "pkg:npm/a", "3.0.0", []string{eol}, VerdictOK},
		{"alias", "pkg:npm/alias", "2.0.0", []string{eol}, VerdictEndOfLife},
		{"unknown", "pkg:npm/b", "3.0.0", []string{eol}, VerdictNoData},
		{"before oldest line", "pkg:npm/a", "1.0.0", []string{eol}, VerdictNoData},
		{"extended support", "pkg:npm/a", "2.0.0", []string{eol, extended}, VerdictUnsupported},
		{"gem prerelease", "pkg:npm/a", "6.1.0.rc1", []string{`"vers":"vers:gem/<6.1.0","event":"deprecated"`}, VerdictDeprecated},
		{"maven qualifier", "pkg:npm/a", "2.5.0-alpha", []string{`"vers":"vers:maven/<2.5.0","event":"deprecated"`}, VerdictDeprecated},
		{"deb order", "pkg:npm/a", "0~rc1", []string{`"vers":"vers:deb/1.0","event":"end-of-life"`}, VerdictNoData},
		{"apk order", "pkg:npm/a", "1.0_rc1", []string{`"vers":"vers:apk/1.0","event":"end-of-life"`}, VerdictNoData},
		{"rpm order", "pkg:npm/a", "0.9~rc1", []string{`"vers":"vers:rpm/1.0","event":"end-of-life"`}, VerdictNoData},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result, err := verdictChecker(t, tc.rules...).Check(tc.purl, tc.version)
			if err != nil || result.Verdict != tc.want {
				t.Fatalf("got %q, %v; want %q", result.Verdict, err, tc.want)
			}
		})
	}
}
