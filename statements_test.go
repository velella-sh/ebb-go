package ebb

import (
	"encoding/json"
	"testing"
)

func TestSupportStatement(t *testing.T) {
	ghc := `{"id":"ghc","purl":"pkg:generic/ghc","title":"t","summary":"s","severity":"low",
		"vers":"vers:semver/>=9.2.0|<9.6.0-0","event":"deprecated",
		"sources":[{"title":"t","url":"https://example.com","accessedAt":"2026-01-01"}]}`
	checker, err := NewChecker(WithRegistry(&Registry{SchemaVersion: "ebb.registry.v2", Rules: []json.RawMessage{json.RawMessage(ghc)}}))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		purl, version string
		verdict       Verdict
		reason        string
		stated        bool
	}{
		{"pkg:generic/ghc", "v9.8.2", VerdictOK, "", true},
		{"pkg:generic/ghc", "9.0.2", VerdictNoData, "support-not-stated", true},
		{"pkg:generic/ghc", "9.4.8", VerdictDeprecated, "", false},
		{"pkg:generic/unreal-engine", "5.5", VerdictNoData, "support-not-stated", true},
		{"pkg:chocolatey/unity", "2022.3", VerdictNoData, "support-not-stated", true},
		{"pkg:npm/missing", "1.0.0", VerdictNoData, "", false},
	} {
		got, err := checker.Check(tc.purl, tc.version)
		if err != nil {
			t.Fatal(err)
		}
		if got.Verdict != tc.verdict || got.Reason != tc.reason || (got.SupportStatement != nil) != tc.stated {
			t.Errorf("%s %s: got %s %q %v", tc.purl, tc.version, got.Verdict, got.Reason, got.SupportStatement)
		}
	}
}
