package ebb

import (
	"encoding/json"
	"os"
	"testing"
)

func fieldChecker(t *testing.T, overrides map[string]any) *Checker {
	t.Helper()
	data, err := os.ReadFile("testdata/extension-fields.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct{ Rules []map[string]any }
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	rule := cases[0].Rules[0]
	delete(rule, "releaseLineDeadlines")
	for key, value := range overrides {
		rule[key] = value
	}
	raw, err := json.Marshal(rule)
	if err != nil {
		t.Fatal(err)
	}
	checker, err := NewChecker(WithRegistry(&Registry{SchemaVersion: "ebb.registry.v2", Rules: []json.RawMessage{raw}}))
	if err != nil {
		t.Fatal(err)
	}
	return checker
}

func TestOptionalRuleFields(t *testing.T) {
	fields := map[string]any{
		"purl":                     "pkg:npm/%40org/lib",
		"x-npm":                    map[string]string{"package": "wrong"},
		"x-release-line-deadlines": map[string]string{"1": "2020-01-01"},
		"x-custom":                 map[string]string{"endOfLifeMonth": "2020-01"},
		"x-ruby":                   map[string]bool{"estimated": true},
		"x-ical":                   map[string]int{"sequence": 7},
	}
	match := func(c *Checker, version string) Rule {
		t.Helper()
		result, err := c.Check("pkg:npm/%40org/lib", version)
		if err != nil || len(result.Matches) != 1 {
			t.Fatalf("%+v, %v", result, err)
		}
		return result.Matches[0]
	}
	old := match(fieldChecker(t, fields), "1.5.0")
	if old.Package != "@org/lib" || old.Deadline != "2020-01-01" || old.EndOfLifeMonth != "2020-01" || !*old.Estimated || *old.CalendarSequence != 7 {
		t.Fatalf("legacy: %+v", old)
	}
	fields["releaseLineDeadlines"] = map[string]string{"1": "2025-01-01", "1.5": "2024-01-01"}
	fields["estimated"] = false
	fields["calendarSequence"] = 0
	fields["endOfLifeMonth"] = "2024-01"
	c := fieldChecker(t, fields)
	current := match(c, "1.5.0")
	if current.Deadline != "2024-01-01" || current.EndOfLifeMonth != "2024-01" || *current.Estimated || *current.CalendarSequence != 0 {
		t.Fatalf("core: %+v", current)
	}
	current.ReleaseLineDeadlines["1"] = "2026-01-01"
	*current.Estimated = true
	*current.CalendarSequence = 1
	again := match(c, "1.6.0")
	if again.Deadline != "2025-01-01" || *again.Estimated || *again.CalendarSequence != 0 || match(c, "2.0.0").Deadline != "" {
		t.Fatalf("reused checker: %+v", again)
	}
	fields["x-usage"] = map[string]string{"scope": "source"}
	result, err := fieldChecker(t, fields).Check("pkg:npm/%40org/lib", "1.5.0")
	if err != nil || len(result.Matches) != 0 {
		t.Fatalf("source rule: %+v, %v", result, err)
	}
}

func TestDerivedNames(t *testing.T) {
	for _, tc := range []struct{ purl, ecosystem, pkg, action string }{
		{"pkg:pub/my%5Flib", "dart", "my_lib", ""},
		{"pkg:github/actions/check%6Fut", "github-actions", "", "actions/checkout"},
		{"pkg:github/python/cpython", "python", "", ""},
	} {
		c := fieldChecker(t, map[string]any{"purl": tc.purl, "ecosystem": tc.ecosystem})
		result, err := c.Check(tc.purl, "1.0.0")
		if err != nil || len(result.Matches) != 1 || result.Matches[0].Package != tc.pkg || result.Matches[0].Action != tc.action {
			t.Errorf("%s: %+v, %v", tc.purl, result, err)
		}
	}
}
