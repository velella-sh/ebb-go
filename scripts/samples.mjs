// Run from the temporary npm install directory after "ebb update --data-version".
import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { readFileSync, writeFileSync } from "node:fs";

const path = process.env.EBB_VERIFIED_BUNDLE;
const { files, manifest } = JSON.parse(readFileSync(path));
assert.equal(manifest.version, process.env.DATA_VERSION);
const rules = Object.values(files).flatMap(file => file.rules ?? []);
assert.ok(rules.length > 0);

function cli(args, input) {
  const result = spawnSync(process.execPath,
    ["--import", "./pin.mjs", "node_modules/.bin/ebb", ...args, "--json"],
    { input, encoding: "utf8", maxBuffer: 128 * 1024 * 1024 });
  if (result.error) throw result.error;
  assert.ok(result.status === 0 || (args[0] === "check-all" && result.status === 1), result.stderr);
  return JSON.parse(result.stdout);
}
const data = cli(["data-status"]);
assert.equal(data.source, "pinned");
assert.equal(data.contentDigest, manifest.contentDigest);

const queries = rules.map(({ purl, vers }) => {
  const first = vers.slice(vers.indexOf("/") + 1).split("|")[0];
  const version = first === "*" ? "1.0.0" : first.startsWith("<") ? "0.0.0" :
    decodeURIComponent(first.replace(/^(?:>=?|!?=)/, ""));
  return { purl, version };
});
const { results } = cli(["check-all"], queries.map(q => `${q.purl}@${encodeURIComponent(q.version)}\n`).join(""));
assert.equal(results.length, rules.length);
const events = new Map(rules.map(r => [r.id, r.event]));
// The CLI abbreviates lifecycle events and groups scheduled dates.
const names = {
  "end-of-support": "unsupported",
  "scheduled-end-of-life": "scheduled",
  "end-of-active-support": "scheduled",
  "end-of-extended-support": "scheduled",
};
const samples = results.map(({ matches, version, coverage, status }, i) => {
  assert.equal(version, queries[i].version);
  const first = matches[0];
  for (const match of matches) {
    const event = events.get(match.ruleId);
    assert.ok(event, match.ruleId);
    assert.equal(match.event, names[event] ?? event, match.ruleId);
  }
  // "no-data" also has no match, for example when a rule applies to source code only.
  assert.equal(!["ok", "no-data"].includes(status), Boolean(first), rules[i].id);
  return {
    id: rules[i].id, query: queries[i],
    expected: {
      status: first ? "affected" : coverage === "none" ? "unknown" : "no-match",
      event: first ? events.get(first.ruleId) : null,
      deadline: first?.date ?? null,
      matchedRuleIds: matches.map(m => m.ruleId),
    },
  };
});
writeFileSync(path + ".samples", JSON.stringify(samples));
console.log(`${manifest.version}: ${samples.length} CLI samples`);
