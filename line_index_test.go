package ebb

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"testing"
)

func TestLineIndexVectors(t *testing.T) {
	data, err := os.ReadFile("testdata/line-index.json")
	if err != nil {
		t.Fatal(err)
	}
	type file struct{ Name, File, PURL string }
	var vectors struct {
		Files   []file
		Queries []struct {
			PURL   string
			States []LineState
		}
		Reject []file
	}
	if err := json.Unmarshal(data, &vectors); err != nil {
		t.Fatal(err)
	}
	decode := func(value string) []byte {
		bytes, err := base64.StdEncoding.DecodeString(value)
		if err != nil {
			t.Fatal(err)
		}
		return bytes
	}
	if len(vectors.Files) == 0 || len(vectors.Reject) == 0 {
		t.Fatal("no vectors")
	}
	for _, valid := range vectors.Files {
		index, err := OpenLineIndex(decode(valid.File))
		if err != nil {
			t.Fatalf("%s: %v", valid.Name, err)
		}
		for _, query := range vectors.Queries {
			states, err := index.Lookup(query.PURL)
			if err != nil || !reflect.DeepEqual(states, query.States) {
				t.Fatalf("%s %s: %+v, %v", valid.Name, query.PURL, states, err)
			}
		}
	}
	for _, invalid := range vectors.Reject {
		index, err := OpenLineIndex(decode(invalid.File))
		if err == nil {
			_, err = index.Lookup(invalid.PURL)
		}
		if !errors.Is(err, ErrLineIndex) {
			t.Errorf("%s: %v", invalid.Name, err)
		}
	}
}
