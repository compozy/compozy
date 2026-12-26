#!/usr/bin/env bun
// Generates the Lucide icon-slug allowlist embedded by internal/config.
//
// The picker searches Lucide's tags, and the sprite also renders aliases for
// icons saved by earlier releases. The daemon accepts every renderable slug.
import { mkdirSync, readFileSync, writeFileSync } from "node:fs";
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
const current = readCurrent(outputPath);

// Preserve the source license, view boxes and aliases in each separately cached asset.
const prefix = sprite.slice(0, sprite.indexOf("<symbol"));
const suffix = sprite.slice(sprite.lastIndexOf("</symbol>") + "</symbol>".length);
const groups = new Map();
const byName = new Map();
for (const [symbol, name] of sprite.matchAll(
  /<symbol\b[^>]*\sid="([a-z0-9-]+)"[^>]*>[\s\S]*?<\/symbol>/g
)) {
  byName.set(name, symbol);
  const first = name[0];
  const group = groups.get(first) ?? [];
  group.push(symbol);
  groups.set(first, group);
}
if ([...groups.values()].flat().length !== slugs.length)
  throw new Error("Cannot split every Lucide symbol.");
const directory = join(root, "web/src/systems/profiles/assets/lucide");
const changed = [];
for (const [letter, symbols] of groups) {
  const path = join(directory, `lucide-${letter}.svg`);
  // A fragment in an external SVG can only use a symbol in that same file.
  // Set iteration also visits newly added dependencies and deduplicates shared targets.
  const local = new Set(symbols);
  for (const symbol of local) {
    for (const [, target] of symbol.matchAll(/<use\b[^>]*\bhref="#([^"]+)"/g)) {
      const dependency = byName.get(target);
      if (!dependency) throw new Error(`Lucide has no symbol for #${target}.`);
      local.add(dependency);
    }
  }
  const data = prefix + [...local].join("\n    ") + suffix;
  if (readCurrent(path) === data) continue;
  changed.push(path);
  if (args.has("--write")) {
    mkdirSync(directory, { recursive: true });
    writeFileSync(path, data);
  }
}

if (args.has("--write")) {
  if (next !== current) writeFileSync(outputPath, next);
  process.exit(0);
}
if (next === current && changed.length === 0) process.exit(0);
process.stdout.write(
  "Update the Lucide allowlist and profile sprites.\n" +
    changed.map(file => file + "\n").join("") +
    "Run make codegen or scripts/sync-lucide-icons.mjs --write.\n" +
    describeDrift(current, next)
);
if (args.has("--check")) process.exit(1);

function readCurrent(file) {
  try {
    return readFileSync(file, "utf8");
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
