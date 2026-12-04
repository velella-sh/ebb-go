#!/usr/bin/env bash
# Run the Ebb consumer conformance suite against this module.
#
# The suite is built from the commit recorded in CONFORMANCE_SHA with
# tools/conformance-asset.py, verified with sha256sum --check, extracted, and run
# with the Ebb CLI from the same commit. Usage: scripts/conformance.sh [workdir]
set -euo pipefail

here="$(cd "$(dirname "$0")/.." && pwd)"
sha="$(tr -d '[:space:]' < "$here/CONFORMANCE_SHA")"
work="${1:-$(mktemp -d)}"
mkdir -p "$work"

if [ ! -d "$work/ebb/.git" ]; then
  git init -q "$work/ebb"
  git -C "$work/ebb" remote add origin "${EBB_REPO:-https://github.com/velella-sh/ebb.git}"
fi
git -C "$work/ebb" fetch -q --depth 1 origin "$sha"
git -C "$work/ebb" checkout -q --detach FETCH_HEAD
test "$(git -C "$work/ebb" rev-parse HEAD)" = "$sha"

(cd "$work/ebb" && npm ci --silent && npm run build --silent)

python3 "$work/ebb/tools/conformance-asset.py" "$work/asset"
(cd "$work/asset" && sha256sum --check ./*.sha256 && rm -rf suite && mkdir suite && tar -xzf ./*.tar.gz -C suite)

adapter="$work/ebb-go-conformance"
(cd "$here" && go build -o "$adapter" ./cmd/ebb-conformance)
capabilities="$("$adapter" -capabilities)"
schemes="$(jq -er '.schemes | join(",")' <<<"$capabilities")"
profiles="$(jq -er '.profiles | join(",")' <<<"$capabilities")"

status=0
for name in matching events predictions aliases; do
  node "$work/ebb/dist/src/bin.js" conformance consumer \
    --schemes "$schemes" --profiles "$profiles" \
    --vectors "$work/asset/suite/conformance/vectors/$name.json" \
    --report "$work/report-$name.json" -- "$adapter" || status=1
done
exit "$status"
