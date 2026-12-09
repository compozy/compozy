#!/usr/bin/env bun
// Generates the Lucide icon-slug allowlist embedded by internal/config.
//
// The picker searches Lucide's tags, and the sprite also renders aliases for
// icons saved by earlier releases. The daemon accepts every renderable slug.
import { readFileSync, writeFileSync } from "node:fs";
import { createRequire } from "node:module";
import { join } from "node:path";

const root = process.cwd();
const args = new Set(process.argv.slice(2));
const outputPath = join(root, "internal/config/lucide_icons.gen.txt");

const resolve = createRequire(join(root, "web/package.json")).resolve;
const sprite = readFileSync(resolve("lucide-static/sprite.svg"), "utf8");
const slugs = [
  ...new Set(Array.from(sprite.matchAll(/<symbol\b[^>]*\sid="([a-z0-9-]+)"/g), match => match[1])),
].sort();
if (slugs.length === 0) throw new Error("lucide-static/sprite.svg contains no icons");
const next = slugs.join("\n") + "\n";
const current = readCurrent();

if (args.has("--write")) {
  if (next !== current) writeFileSync(outputPath, next);
  process.exit(0);
}
if (next === current) process.exit(0);
process.stdout.write(
  "internal/config/lucide_icons.gen.txt is out of sync with lucide-static.\n" +
    "Run make codegen or scripts/sync-lucide-icons.mjs --write.\n" +
    describeDrift(current, next)
);
if (args.has("--check")) process.exit(1);

function readCurrent() {
  try {
    return readFileSync(outputPath, "utf8");
  } catch (error) {
    if (error.code === "ENOENT") return "";
    throw error;
  }
}

function describeDrift(before, after) {
  const parse = text => new Set(text.split("\n").filter(Boolean));
  const previous = parse(before);
  const upcoming = parse(after);
  const added = [...upcoming].filter(slug => !previous.has(slug));
  const removed = [...previous].filter(slug => !upcoming.has(slug));
  return (
    (added.length > 0 ? "+ " + added.join("\n+ ") + "\n" : "") +
    (removed.length > 0 ? "- " + removed.join("\n- ") + "\n" : "")
  );
}
