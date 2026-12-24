package main

import (
	"encoding/json"
	"testing"
)

func TestReplacementsAndInvalidDate(t *testing.T) {
	var input vector
	if err := json.Unmarshal([]byte(`{"profiles":["replacements"],
		"rules":[{"id":"a","purl":"pkg:npm/a","vers":"vers:npm/*","event":"deprecated","title":"t","summary":"s","severity":"low",
			"replacements":[{"purl":"pkg:npm/z","name":"z","kind":"package"},{"purl":"pkg:npm/b","name":"b","kind":"package","vers":"vers:npm/>=2"}],
			"sources":[{"title":"s","url":"https://example.com","accessedAt":"2026-01-01"}]}],
		"query":{"purl":"pkg:npm/a","version":"1.0.0","asOf":"2026-01-01"}}`), &input); err != nil {
		t.Fatal(err)
	}
	for asOf, want := range map[string]string{
		"2026-01-01": `{"status":"affected","event":"deprecated","deadline":null,"matchedRuleIds":["a"],"replacements":[{"purl":"pkg:npm/z","kind":"package"},{"purl":"pkg:npm/b","kind":"package","vers":"vers:npm/\u003e=2"}]}`,
		"2026-13-01": `{"status":"invalid-date","event":null,"deadline":null,"matchedRuleIds":[],"replacements":[]}`,
	} {
		input.Query.AsOf = asOf
		out, err := evaluate(input)
		if err != nil {
			t.Fatal(err)
		}
		if got, _ := json.Marshal(out); string(got) != want {
			t.Errorf("asOf %s:\ngot  %s\nwant %s", asOf, got, want)
		}
	}
}
