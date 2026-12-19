package main

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

func TestExtensionFields(t *testing.T) {
	data, err := os.ReadFile("../../testdata/extension-fields.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		vector
		Expected answer `json:"expected"`
	}
	if err = json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) != 3 {
		t.Fatalf("got %d extension vectors", len(cases))
	}
	for _, tc := range cases {
		t.Run(tc.ID, func(t *testing.T) {
			got, err := evaluate(tc.vector)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tc.Expected) {
				t.Fatalf("got %+v, want %+v", got, tc.Expected)
			}
		})
	}
}
