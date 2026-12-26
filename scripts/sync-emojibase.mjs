#!/usr/bin/env bun
// Mirrors the Emojibase JSON the identity emoji picker fetches into web/public,
// so Vite serves it natively in dev and build with no CDN and no copy plugin.
// The picker reads a subset of the pinned release. Compare its compact bytes on every generation.
import { mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { createRequire } from "node:module";
import { dirname, join } from "node:path";

const root = process.cwd();
const args = new Set(process.argv.slice(2));
const resolve = createRequire(join(root, "packages/ui/package.json")).resolve;
const files = ["en", "pt"].flatMap(locale =>
  ["data.json", "messages.json"].map(name => ({
    source: `emojibase-data/${locale}/${name}`,
    output: `web/public/assets/emojibase/${locale}/${name}`,
  }))
);

const drifted = [];
for (const file of files) {
  const source = JSON.parse(readFileSync(resolve(file.source), "utf8"));
  const next =
    JSON.stringify(
      file.source.endsWith("/data.json")
        ? source.map(({ emoji, label, version, group, subgroup, tags, skins }) => ({
            emoji,
            label,
            version,
            group,
            subgroup,
            tags,
            skins: skins?.map(({ emoji, tone }) => ({ emoji, tone })),
          }))
        : source
    ) + "\n";
  const outputPath = join(root, file.output);
  if (readCurrent(outputPath) === next) continue;
  drifted.push(file.output);
  if (args.has("--write")) {
    mkdirSync(dirname(outputPath), { recursive: true });
    writeFileSync(outputPath, next);
  }
}

if (args.has("--write") || drifted.length === 0) process.exit(0);
process.stdout.write(
  "web/public/assets/emojibase is out of sync with emojibase-data:\n" +
    drifted.map(file => "  " + file + "\n").join("") +
    "Run make codegen or scripts/sync-emojibase.mjs --write.\n"
);
if (args.has("--check")) process.exit(1);

function readCurrent(path) {
  try {
    return readFileSync(path, "utf8");
  } catch (error) {
    if (error.code === "ENOENT") return "";
    throw error;
  }
}
