package ebb

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

func TestReleaseLineVectors(t *testing.T) {
	data, err := os.ReadFile("testdata/release-line.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		ID       string
		Document json.RawMessage
		Rules    []map[string]any
		Query    struct{ PURL, Version string }
		Expected struct {
			Status  string
			Matches []struct{ RuleID string }
		}
	}
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) != 6 {
		t.Fatalf("got %d release line vectors", len(cases))
	}
	for _, tc := range cases {
		t.Run(tc.ID, func(t *testing.T) {
			if tc.Document != nil {
				registry, err := LoadRegistry(bytes.NewReader(tc.Document))
				if err == nil {
					_, err = NewChecker(WithRegistry(registry))
				}
				if (err == nil) != (tc.Expected.Status == "valid") {
					t.Fatalf("want %s, got %v", tc.Expected.Status, err)
				}
				return
			}
			check := func() Result {
				raw, err := json.Marshal(tc.Rules[0])
				if err != nil {
					t.Fatal(err)
				}
				result, err := Check(tc.Query.PURL, tc.Query.Version, WithRegistry(&Registry{SchemaVersion: "ebb.registry.v2", Rules: []json.RawMessage{raw}}))
				if err != nil || len(result.Matches) != 1 {
					t.Fatalf("%+v, %v", result, err)
				}
				return result
			}
			with := check()
			match := &with.Matches[0]
			if match.ReleaseDate != "2025-10-28" || match.LTS == nil || !*match.LTS || match.ID != tc.Expected.Matches[0].RuleID {
				t.Fatalf("metadata: %+v", *match)
			}
			delete(tc.Rules[0], "releaseDate")
			delete(tc.Rules[0], "lts")
			match.ReleaseDate, match.LTS = "", nil
			if without := check(); !reflect.DeepEqual(with, without) {
				t.Fatalf("verdict changed: %+v, %+v", with, without)
			}
		})
	}
}
