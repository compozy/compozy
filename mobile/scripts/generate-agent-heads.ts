#!/usr/bin/env bun
// Writes or checks mobile/src/components/ui/agent-heads.generated.json, the heads of the agent
// characters for the phone. The drawings of packages/ui/src/agent-looks are the only source.
// Usage: bun mobile/scripts/generate-agent-heads.ts --write | --check

import { readFileSync, writeFileSync } from "node:fs";
import { join, relative } from "node:path";
import { fileURLToPath } from "node:url";
import { gzipSync } from "node:zlib";

import { CHARACTERS } from "../../packages/ui/src/agent-looks/library/characters";
import { buildHeads } from "./agent-heads/build-heads";

const repoRoot = fileURLToPath(new URL("../../", import.meta.url));
const outputPath = join(repoRoot, "mobile/src/components/ui/agent-heads.generated.json");
const target = relative(repoRoot, outputPath);

const art = buildHeads(Object.values(CHARACTERS).flat());
// The formatter of the repository keeps this layout.
const json = `${JSON.stringify(art, null, 4)}\n`;

if (process.argv.includes("--check")) {
  let current = "";
  try {
    current = readFileSync(outputPath, "utf8");
  } catch {
    current = "";
  }
  if (current !== json) {
    console.error(`${target} is stale. Run \`bun run heads\` in mobile/ and commit the result.`);
    process.exit(1);
  }
  console.log(`${target} is current.`);
} else {
  writeFileSync(outputPath, json);
  // Metro puts the text without spaces in the bundle.
  const packed = JSON.stringify(art);
  const count = Object.keys(art.heads).length;
  console.log(
    `Wrote ${target}: ${count} heads, ${packed.length} bytes, ${gzipSync(packed).length} with gzip.`
  );
}
