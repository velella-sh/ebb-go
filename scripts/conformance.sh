#!/usr/bin/env bash
# Run the Ebb consumer conformance suite from the signed release asset.
#
# Downloads ebb-conformance-<version>.tar.gz from the velella-sh/ebb GitHub Release,
# verifies it with sha256sum --check and gh attestation verify, extracts it, and runs
# it against this module with the published @velella/ebb CLI of the same version.
# Needs gh (authenticated for attestation verification), jq, node/npx, go.
# Usage: scripts/conformance.sh [workdir]
set -euo pipefail

version="${EBB_ASSET_VERSION:-0.3.0}"
here="$(cd "$(dirname "$0")/.." && pwd)"
work="${1:-$(mktemp -d)}"
mkdir -p "$work/asset"

name="ebb-conformance-$version.tar.gz"
gh release download "v$version" --repo velella-sh/ebb --dir "$work/asset" --clobber \
  --pattern "$name" --pattern "$name.sha256" --pattern "$name.sigstore.json"
(cd "$work/asset" && sha256sum --check "$name.sha256")
gh attestation verify "$work/asset/$name" --repo velella-sh/ebb --source-ref "refs/tags/v$version"
rm -rf "$work/asset/suite" && mkdir "$work/asset/suite"
tar -xzf "$work/asset/$name" -C "$work/asset/suite"

adapter="$work/ebb-go-conformance"
(cd "$here" && go build -o "$adapter" ./cmd/ebb-conformance)
capabilities="$("$adapter" -capabilities)"
schemes="$(jq -er '.schemes | join(",")' <<<"$capabilities")"
profiles="$(jq -er '.profiles | join(",")' <<<"$capabilities")"

status=0
for vector in matching events predictions aliases extension-fields replacements dates vers-edges; do
  vectors="$work/asset/suite/conformance/vectors/$vector.json"
  if [[ "$vector" == extension-fields && ! -f "$vectors" ]]; then
    vectors="$here/testdata/extension-fields.json"
  fi
  npx --yes "@velella/ebb@$version" conformance consumer \
    --schemes "$schemes" --profiles "$profiles" \
    --vectors "$vectors" \
    --report "$work/asset-report-$vector.json" -- "$adapter" || status=1
done
exit "$status"
