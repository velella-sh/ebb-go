// Pin the signed release even when the CLI bundles newer rules.
import "@velella/ebb";
import { configureActiveData, getActiveDataSync } from "@velella/ebb/data-source";
import { setDataLoader } from "@velella/ebb/data/load";
import { readFileSync } from "node:fs";

configureActiveData({ pinnedVersion: process.env.DATA_VERSION });
const snapshot = getActiveDataSync();
// The 0.2.4 CLI routes Maven only to Java, Scala and OSV for pinned data.
// Include all verified registries so Android Maven packages are visible too.
if (!snapshot.registryOwners) {
  const { manifest } = JSON.parse(readFileSync(process.env.EBB_VERIFIED_BUNDLE));
  const registries = manifest.files.filter(f => f.kind === "registry").map(f => f.ecosystem);
  setDataLoader({ ...snapshot, registryOwners: () => registries });
}
