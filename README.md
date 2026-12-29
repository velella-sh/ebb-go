# Ebb Go reader module

The module path is `github.com/velella-sh/ebb-go` and the package name is `ebb`. The sole dependency is the pinned upstream Package URL parser, `packageurl-go`.

- `PURLIdentity` parses a PURL and keeps its canonical type, namespace and name. Conformance tests use the repository's upstream vectors for generic, npm, Go, PyPI and GitHub PURLs.
- `VersContains` orders every VERS scheme that Ebb data uses. `semver`, `npm`, `golang`, `cargo` and `composer` share SemVer, `pep440` and `pypi` share PEP 440, and `intdot`, `lexicographic`, `maven`, `nuget` and `gem` have their own order. `apk`, `deb` and `rpm` ranges match only exact builds. Check the error before interpreting the Boolean result. `ErrUnsupportedScheme` identifies a scheme this reader cannot evaluate.
- `LoadRegistry` reads a v2 registry envelope from an `io.Reader`. `LoadBundle` reads a v2 bundle (v1 was retired in Ebb 0.2.7) and checks its exact SHA-256, the SHA-256 and size of each file, and the manifest's content address. Both cap input at 512 MiB per document. Use `LoadRegistryWithLimit(r, maxBytes)` or `LoadBundleWithLimit(r, digest, maxBytes)` for a positive byte limit. Reuse one `NewChecker` per snapshot to index PURLs once. Rules remain JSON for caller-level validation and matching.

## Install

Add a pinned version to a module. This starts a new one in an empty directory, with Go 1.26 or later.

```sh
go mod init quickstart
go get github.com/velella-sh/ebb-go@v0.4.0
```

## Check a component

Download the newest signed data from its fixed address and verify it in an empty directory. This needs curl and [Cosign](https://docs.sigstore.dev/cosign/system_config/installation/).

```sh
base=https://github.com/velella-sh/ebb/releases/download/data-latest
for file in ebb-data-latest.json ebb-data-latest.json.sigstore.json ebb-data-latest.json.sha256; do
  curl -fsSLO "$base/$file"
done
sha256sum --check ebb-data-latest.json.sha256
cosign verify-blob --bundle ebb-data-latest.json.sigstore.json \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  --certificate-identity-regexp '^https://github\.com/velella-sh/ebb/\.github/workflows/data-release\.yml@refs/(?:tags/data-v\d{4}\.\d{2}\.\d{2}(?:\.\d+)?|heads/main)$' \
  ebb-data-latest.json
```

Save this as `main.go`.

```go
package main

import (
	"fmt"
	"log"
	"os"
	"strings"

	ebb "github.com/velella-sh/ebb-go"
)

func main() {
	sum, err := os.ReadFile("ebb-data-latest.json.sha256")
	if err != nil {
		log.Fatal(err)
	}
	f, err := os.Open("ebb-data-latest.json")
	if err != nil {
		log.Fatal(err)
	}
	defer f.Close()
	bundle, err := ebb.LoadBundle(f, strings.Fields(string(sum))[0])
	if err != nil {
		log.Fatal(err)
	}
	checker, err := ebb.NewChecker(ebb.WithBundle(bundle))
	if err != nil {
		log.Fatal(err)
	}
	result, err := checker.Check("pkg:npm/next", "12.3.4")
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(result.Verdict, result.Event)
	for _, rule := range result.Matches {
		fmt.Println(rule.ID, rule.Deadline, rule.Sources[0].URL)
	}
}
```

Run it.

```sh
go mod tidy
go run .
```

It prints the same answer as `ebb check`.

```text
unsupported end-of-support
npm.package.next.12.support-end 2023-10-26 https://nextjs.org/support-policy
```

`result.Verdict` is the status word that the Ebb TypeScript package and the other readers use: `deprecated`, `unsupported`, `end-of-life`, `removed` or `scheduled` when a rule matches, `ok` for a known component outside every range, and `no-data` when Ebb has no rules for the component or the version is older than every finished release line. `no-data` is not evidence of support. Read the error before using the result: `ErrUnsupportedScheme` means the module cannot make the comparison.

## Options

Pass `WithRegistry` or `WithBundle` to `Check` to evaluate caller-supplied data. `Result.Verdict` holds the status word that the Ebb TypeScript package and the other readers use: `deprecated`, `unsupported`, `end-of-life`, `removed` or `scheduled` when a rule matches, `ok` for a known component outside every range, and `no-data` when Ebb has no rules for it or the version is older than every finished release line. For GHC, R, Zig, Julia, Unity, Unreal Engine, WordPress and Magento Open Source the vendor's support statement is recorded too: a version that no rule matches and the statement does not list is `no-data`, with `Result.Reason` set to `support-not-stated`. `Result.SupportStatement` carries the statement's URL and the day it was read. `no-data` is not evidence of support. `WithAliases` adds reviewed pairs of equivalent PURLs.

`Result.Status` and its `Affected`, `NotAffected` and `Unknown` constants are deprecated and will be removed in the release after next. The [status mapping](https://velella.sh/ebb/spec/status-words/) lists every value.

Read the error before using the result. A matching rule retains the event, any announced date, and its sources. An empty deadline remains unknown. The checker keeps the event from the stored snapshot.

Optional `WithPredictions` input follows the draft prediction profile. A result keeps the estimated date, bounds and confidence in its separate `Predictions` field. An estimate never changes the coverage result, and a dated end-of-life rule supersedes it. Current published registries supply no prediction field. [Draft prediction profile](https://velella.sh/ebb/spec/predictions/)

For repeated calls, create one `NewChecker` and reuse it across components. The [CycloneDX example](examples/sbom/README.md) shows this with a checked-in SBOM.

### Optional rule fields

Matches also expose `Replacements`, the structured migration targets in the order the rule records them.

Matches expose `ReleaseDate` and `LTS` when a rule records them. An empty date is unknown and a nil `LTS` means no vendor designation. Neither changes the result. The loader rejects `lts: false` and a release date that is invalid or later than the deadline. Tests use a copy of the release line cases from the 0.2.4 conformance asset.

Matches also expose `ReleaseLineDeadlines`, `EndOfLifeMonth`, `Estimated` and `CalendarSequence`. A nil pointer distinguishes an absent estimate or sequence from false or zero. `Package` (npm and pub) and `Action` (GitHub Actions) come from the decoded PURL. A line map takes precedence over the rule deadline. The reader checks major.minor before major and leaves the date unknown for unlisted lines. Rules with `usageScope` set to `source` cannot match a component check.

Core values take precedence over legacy extensions. For releases without the new vectors, tests use a copy of [the upstream extension cases](https://github.com/velella-sh/ebb/blob/2f9dbc18ba3cafd1c1dbbf5b31333ac5ea83b69f/conformance/vectors/extension-fields.json).

## Release line states

`OpenLineIndex` reads the [line index](https://velella.sh/ebb/spec/line-index/) that an Ebb data release carries as `ebb-lines-<version>.idx`. Verify its Sigstore bundle first. `Lookup` takes a versionless package URL in canonical form and returns the state of each release line. A state never changes a verdict, and a quiet line is not end of life.

```go
index, err := ebb.OpenLineIndex(data)
states, err := index.Lookup("pkg:npm/webpack")
```

## Verify a release before loading

Use the signed-release instructions to verify the downloaded bundle and release log with `cosign verify-blob`, the release workflow's GitHub identity and its OIDC issuer. Pass the verified log's `bundleSha256` for that version to `LoadBundle`. Scanners supply their own readers and choose where to obtain the bytes. [Ebb release verification](https://velella.sh/ebb/verify/)

## Develop

The minimum is Go 1.26. The [Go release policy](https://go.dev/doc/devel/release#policy) supports Go 1.26 and 1.27 as of 28 November 2026. Run the checks from the repository root. Test fixtures live in `testdata/`.

```bash
go build ./...
go test ./...
go vet ./...
go install golang.org/x/vuln/cmd/govulncheck@v1.10.0
govulncheck ./...
```

The conformance adapter reads newline-delimited vectors from stdin and writes one JSON result per line to stdout. `scripts/conformance.sh` downloads the signed `ebb-conformance-0.3.0.tar.gz` release asset of [velella-sh/ebb](https://github.com/velella-sh/ebb), verifies it with `sha256sum --check` and `gh attestation verify`, and runs it against the adapter with the published `@velella/ebb@0.3.0` CLI. It needs the authenticated GitHub CLI (`gh`), Node.js and `jq`.

```bash
scripts/conformance.sh
```

The adapter handles historical projections and reviewed aliases supplied in the vectors. The Go library evaluates the supplied snapshot.

## Conformance baseline

The suite is the `ebb-conformance-0.3.0.tar.gz` asset of the `velella-sh/ebb` v0.3.0 release, attested for `refs/tags/v0.3.0`. The version is set in `scripts/conformance.sh` (`EBB_ASSET_VERSION`). Release notes name this asset version.

## Releases

Releases use ordinary tags of the form `vX.Y.Z` at the repository root. This module replaces `github.com/velella-sh/ebb/readers/go`, which is deprecated.

## Large data and parity

Set `EBB_SCALE_DIR` to the extracted `conformance/profiles/scale` directory and run
`go test -count=1 -v -run '^TestScale$' .`. A local development run on macOS arm64
with Go 1.27.5 loaded and indexed 100,000 rules (305,915,381 bytes across 28
registry files) in 5.09 s and checked all 1,000 vectors in 5.23 ms. These are
single-run timings for the seeded profile, not release certification.

The weekly CI job verifies the latest data release, pins the published Ebb CLI
to it, and compares coverage, event, deadline and ordered rule IDs for one query
per rule. APK, DEB and RPM support exact build lists only. Ordered distro ranges
raise an unsupported scheme error.
