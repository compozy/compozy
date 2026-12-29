#!/usr/bin/env bun
// Generates the list of agent looks embedded by internal/config.
//
// `packages/ui/src/agent-looks/catalog.ts` owns the IDs, the colors, the reserved heads and the
// frozen list of default bodies. The daemon validates and resolves a saved look from this list.
import { readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";

import {
  BODY_CATALOG,
  CHARACTER_CATALOG,
  DEFAULT_BODY_IDS_V1,
  RESERVED_CHARACTERS,
} from "../packages/ui/src/agent-looks/catalog.ts";

const root = process.cwd();
const args = new Set(process.argv.slice(2));
const outputPath = join(root, "internal/config/agent_looks.gen.json");
const messagesPath = join(root, "packages/i18n/messages/agent_looks/en.json");

const characters = [
  ...Object.values(CHARACTER_CATALOG)
    .flat()
    .map(entry => characterRow(entry, false)),
  ...RESERVED_CHARACTERS.map(entry => characterRow(entry, true)),
];
const bodies = Object.values(BODY_CATALOG)
  .flat()
  .map(({ id, color }) => ({ id, color }));
assertCatalog();

const next = emit({ characters, bodies, default_body_ids_v1: DEFAULT_BODY_IDS_V1 });
const current = readCurrent(outputPath);

if (args.has("--write")) {
  if (next !== current) writeFileSync(outputPath, next);
  process.exit(0);
}
if (next === current) process.exit(0);
process.stdout.write(
  "internal/config/agent_looks.gen.json is out of sync with the catalog of agent looks.\n" +
    "Run make codegen or scripts/sync-agent-looks.mjs --write.\n" +
    describeDrift(current, next)
);
if (args.has("--check")) process.exit(1);

function characterRow({ id, color }, reserved) {
  return { id, family: id.slice(0, id.indexOf("/")), color, reserved };
}

function assertCatalog() {
  for (const rows of [characters, bodies]) {
    const seen = new Set();
    for (const { id, color } of rows) {
      if (seen.has(id)) throw new Error(`The look ${id} is in the catalog two times.`);
      if (!/^#[0-9a-f]{6}$/.test(color)) throw new Error(`Use #rrggbb for the color of ${id}.`);
      seen.add(id);
    }
  }
  // The daemon and the web app take the remainder on the same order.
  const sorted = [...DEFAULT_BODY_IDS_V1].sort();
  if (sorted.some((id, at) => id !== DEFAULT_BODY_IDS_V1[at]))
    throw new Error("Sort DEFAULT_BODY_IDS_V1.");
  // The catalog owns the English names. The other languages translate the messages.
  const messages = JSON.parse(readFileSync(messagesPath, "utf8"));
  const named = [CHARACTER_CATALOG, BODY_CATALOG].flatMap(groups => Object.values(groups).flat());
  for (const { id, name } of named) {
    const key = `agent_looks_library_${id.replace(/[/-]/g, "_")}`;
    if (messages[key] !== name) throw new Error(`Set ${key} to "${name}" in ${messagesPath}.`);
  }
}

// One row for each look keeps the file and its diffs small. oxfmt keeps this layout.
function emit(lists) {
  const blocks = Object.entries(lists).map(([key, rows]) => {
    const lines = rows.map(row => " ".repeat(8) + inline(row));
    return `    ${JSON.stringify(key)}: [\n${lines.join(",\n")}\n    ]`;
  });
  return `{\n${blocks.join(",\n")}\n}\n`;
}

function inline(row) {
  if (typeof row === "string") return JSON.stringify(row);
  const fields = Object.entries(row).map(([key, value]) => `"${key}": ${JSON.stringify(value)}`);
  return `{ ${fields.join(", ")} }`;
}

function readCurrent(file) {
  try {
    return readFileSync(file, "utf8");
  } catch (error) {
    if (error.code === "ENOENT") return "";
    throw error;
  }
}

function describeDrift(before, after) {
  const parse = text => new Set(text.split("\n").map(line => line.trim().replace(/,$/, "")));
  const previous = parse(before);
  const upcoming = parse(after);
  const added = [...upcoming].filter(line => !previous.has(line));
  const removed = [...previous].filter(line => !upcoming.has(line));
  return (
    (added.length > 0 ? "+ " + added.join("\n+ ") + "\n" : "") +
    (removed.length > 0 ? "- " + removed.join("\n- ") + "\n" : "")
  );
}
