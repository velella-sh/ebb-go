#!/usr/bin/env bash
# Run the Ebb consumer conformance suite from the signed release asset.
#
# Downloads ebb-conformance-<version>.tar.gz from the velella-sh/ebb GitHub Release,
# verifies it with sha256sum --check and gh attestation verify, extracts it, and runs
# it against this module with the published @velella/ebb CLI of the same version.
# Needs gh (authenticated for attestation verification), jq, node/npx, go.
# Usage: scripts/conformance.sh [workdir]
set -euo pipefail

version="${EBB_ASSET_VERSION:-0.2.2}"
here="$(cd "$(dirname "$0")/.." && pwd)"
work="${1:-$(mktemp -d)}"
mkdir -p "$work/asset"

name="ebb-conformance-$version.tar.gz"
gh release download "v$version" --repo velella-sh/ebb --dir "$work/asset" --clobber \
  --pattern "$name" --pattern "$name.sha256" --pattern "$name.sigstore.json"
(cd "$work/asset" && sha256sum --check "$name.sha256")
verify=(gh attestation verify "$work/asset/$name" --bundle "$work/asset/$name.sigstore.json"
  --repo velella-sh/ebb --signer-workflow velella-sh/ebb/.github/workflows/conformance-asset.yml)
tag="v$version"
if ! "${verify[@]}" --source-ref "refs/tags/$tag"; then
  ref="$(jq -rn --arg ref "refs/tags/$tag" '$ref | @uri')"
  commit="$(gh api "repos/velella-sh/ebb/commits/$ref" --jq .sha)"
  [[ "$commit" =~ ^[0-9a-f]{40}$ ]]
  "${verify[@]}" --source-ref refs/heads/main \
    --predicate-type https://velella.sh/ebb/attestations/conformance-recovery/v1 --format json |
    jq -e --arg tag "$tag" --arg commit "$commit" \
      'any(.[]; .verificationResult.statement.predicate | .tag == $tag and .commit == $commit)' >/dev/null
fi
rm -rf "$work/asset/suite" && mkdir "$work/asset/suite"
tar -xzf "$work/asset/$name" -C "$work/asset/suite"

adapter="$work/ebb-go-conformance"
(cd "$here" && go build -o "$adapter" ./cmd/ebb-conformance)
capabilities="$("$adapter" -capabilities)"
schemes="$(jq -er '.schemes | join(",")' <<<"$capabilities")"
profiles="$(jq -er '.profiles | join(",")' <<<"$capabilities")"

vectors=(matching events predictions aliases)
if [[ "$version" != 0.2.1 ]]; then
  vectors+=(vers-edges dates replacements)
fi
status=0
for vector in "${vectors[@]}"; do
  npx --yes "@velella/ebb@$version" conformance consumer \
    --schemes "$schemes" --profiles "$profiles" \
    --vectors "$work/asset/suite/conformance/vectors/$vector.json" \
    --report "$work/asset-report-$vector.json" -- "$adapter" || status=1
done
jq -s 'reduce .[] as $report ({pass:0,fail:0,skipped:0};
  .pass += $report.pass | .fail += $report.fail | .skipped += $report.skipped)' "$work"/asset-report-*.json
exit "$status"
