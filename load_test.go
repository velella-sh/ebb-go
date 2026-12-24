package ebb

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
)

const (
	registryFixture = "testdata/examples/registry.v2.example.json"
	fixtureFileSHA  = "ef69878fa6d757fd53be9a988ec8c5fffca37c0c5f55f6d35196b0a0d2eea63c"
	fixtureSetSHA   = "46e6b723b163b36dd9cc0085eba6693151db05a2763d99fa67598a977df89fd0"
)

func TestLoadRegistry(t *testing.T) {
	f, err := os.Open(registryFixture)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	registry, err := LoadRegistry(f)
	if err != nil {
		t.Fatal(err)
	}
	if registry.Ecosystem != "npm" || len(registry.Rules) != 2 {
		t.Fatalf("unexpected registry %s (%d rules)", registry.Ecosystem, len(registry.Rules))
	}
}

func fixtureBundle(t *testing.T) []byte {
	t.Helper()
	registry, err := os.ReadFile(registryFixture)
	if err != nil {
		t.Fatal(err)
	}
	// The bytes and digests correspond to this existing registry after the
	// producer's canonical JSON normalization, including before compacting it.
	return fmt.Appendf(nil, `{
  "manifest": {
    "schemaVersion": "ebb.data-bundle.v2",
    "sequence": 1,
    "version": "2026.11.28",
    "createdAt": "2026-11-28T00:00:00Z",
    "minimumEbbVersion": "0.2.0",
    "contentDigest": "sha256:%s",
    "files": [{
      "path": "registry/npm.json", "kind": "registry",
      "ecosystem": "npm", "schemaVersion": "ebb.registry.v2", "rules": 2,
      "maxReviewAgeDays": 365, "bytes": 1858, "sha256": %q
    }]
  },
  "files": {"registry/npm.json": %s}
}`, fixtureSetSHA, fixtureFileSHA, registry)
}

func TestLoadBundleVerifiesTransportAndContent(t *testing.T) {
	raw := fixtureBundle(t)
	trusted := fmt.Sprintf("sha256:%x", sha256.Sum256(raw))
	bundle, err := LoadBundle(bytes.NewReader(raw), trusted)
	if err != nil {
		t.Fatal(err)
	}
	if bundle.SchemaVersion != "ebb.data-bundle.v2" || bundle.Version != "2026.11.28" ||
		bundle.ContentDigest != "sha256:"+fixtureSetSHA || len(bundle.Files) != 1 {
		t.Fatalf("unexpected bundle %s %s %s", bundle.SchemaVersion, bundle.Version, bundle.ContentDigest)
	}

	modified := bytes.Replace(raw, []byte("request"), []byte("tampered"), 1)
	if bytes.Equal(raw, modified) {
		t.Fatal("fixture was not modified")
	}
	for name, digest := range map[string]string{
		"transport": trusted,
		"inner":     fmt.Sprintf("%x", sha256.Sum256(modified)),
	} {
		t.Run(name, func(t *testing.T) {
			result, err := LoadBundle(bytes.NewReader(modified), digest)
			if result != nil || !errors.Is(err, ErrDigestMismatch) || (name == "inner" && !strings.Contains(err.Error(), "file registry/npm.json")) {
				t.Fatalf("tampered input: got %v, %v", result, err)
			}
		})
	}
	badAddress := bytes.Replace(raw, []byte(fixtureSetSHA), []byte(strings.Repeat("0", 64)), 1)
	result, err := LoadBundle(bytes.NewReader(badAddress), fmt.Sprintf("%x", sha256.Sum256(badAddress)))
	if result != nil || !errors.Is(err, ErrDigestMismatch) || !strings.Contains(err.Error(), "content address") {
		t.Fatalf("changed content digest: got %v, %v", result, err)
	}

	retired := bytes.Replace(raw, []byte("ebb.data-bundle.v2"), []byte("ebb.data-bundle.v1"), 1)
	retired = bytes.Replace(retired, []byte(`"sequence": 1,`), nil, 1)
	if result, err := LoadBundle(bytes.NewReader(retired), fmt.Sprintf("%x", sha256.Sum256(retired))); result != nil || err == nil || !strings.Contains(err.Error(), "unsupported Ebb bundle format") {
		t.Fatalf("retired v1 bundle: got %v, %v", result, err)
	}
}

// Registries published with 0.3.0 carry these top-level sections.
func TestLoadRegistryAcceptsAdvisorySections(t *testing.T) {
	text := `{"schemaVersion":"ebb.registry.v2","ecosystem":"npm","rules":[],"unmaintained":[],"runtimeSupport":[],"supportContext":{}}`
	if _, err := LoadRegistry(strings.NewReader(text)); err != nil {
		t.Fatal(err)
	}
}

func TestLoadRejectsMalformedAndOversizedDocuments(t *testing.T) {
	for _, text := range []string{
		`{"schemaVersion":"ebb.registry.v2","ecosystem":"npm","ecosystem":"debian","rules":[]}`,
		`{"schemaVersion":"ebb.registry.v2","ecosystem":"npm","Rules":[]}`,
		`{"schemaVersion":"ebb.registry.v2","ecosystem":"npm","rules":null}`,
		`{"schemaVersion":"ebb.registry.v2","ecosystem":"npm","rules":[false]}`,
		`{"schemaVersion":"ebb.registry.v2","ecosystem":"npm","rules":[]} {}`,
	} {
		if result, err := LoadRegistry(strings.NewReader(text)); result != nil || err == nil {
			t.Fatalf("accepted malformed registry %s", text)
		}
	}
	stream := io.LimitReader(repeatByte{' '}, 1025)
	if result, err := LoadRegistryWithLimit(stream, 1024); result != nil || err == nil || !strings.Contains(err.Error(), "1024 bytes") {
		t.Fatalf("expected rejected oversized reader, got %v, %v", result, err)
	}
	if _, err := LoadBundle(strings.NewReader("{}"), "malformed"); err == nil {
		t.Fatal("bundle accepted missing expected SHA-256")
	}
	fixture := fixtureBundle(t)
	alias := append([]byte(`{"Files":{},`), fixture[1:]...)
	if result, err := LoadBundle(bytes.NewReader(alias), fmt.Sprintf("%x", sha256.Sum256(alias))); result != nil || err == nil {
		t.Fatalf("bundle accepted a case-insensitive files alias: %v, %v", result, err)
	}
}

type repeatByte struct{ char byte }

func (r repeatByte) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = r.char
	}
	return len(p), nil
}

func TestCanonicalBundleJSON(t *testing.T) {
	input := []byte(`{ "": 1e2, "\ud800\udc00": ["<>&", "\u2028", "\u0001", "\\u2028", -0] }`)
	object, err := decodeDocument(input)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := appendCanonical(nil, object)
	want := "{\"𐀀\":[\"<>&\",\"\u2028\",\"\\u0001\",\"\\\\u2028\",0],\"\":100}"
	if err != nil || string(raw) != want {
		t.Fatalf("canonical JSON = %q, %v; want %q", raw, err, want)
	}
}

func TestDocumentLimits(t *testing.T) {
	if DefaultMaxDocumentBytes <= 346473193 {
		t.Fatal("limit below projection")
	}
	raw := fixtureBundle(t)
	digest := fmt.Sprintf("%x", sha256.Sum256(raw))
	for _, limit := range []int64{-1, 0, 1<<63 - 1, int64(len(raw) - 1), int64(len(raw))} {
		_, err := LoadBundleWithLimit(bytes.NewReader(raw), digest, limit)
		if (err == nil) != (limit == int64(len(raw))) {
			t.Fatalf("limit %d: %v", limit, err)
		}
	}
}
