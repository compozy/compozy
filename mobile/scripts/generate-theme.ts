#!/usr/bin/env bun
// Writes or checks mobile/src/theme/tokens.generated.css from the shared tokens.
// Usage: bun mobile/scripts/generate-theme.ts --write | --check
// `make codegen` runs --write; `make codegen-check` runs --check.

import { readFileSync, writeFileSync } from "node:fs";
import { join, relative } from "node:path";
import { fileURLToPath } from "node:url";

import { buildTheme } from "./theme/build-theme";

const repoRoot = fileURLToPath(new URL("../../", import.meta.url));
const uiSource = join(repoRoot, "packages", "ui", "src");
const outputPath = join(repoRoot, "mobile", "src", "theme", "tokens.generated.css");

const read = (name: string) => readFileSync(join(uiSource, name), "utf8");

const css = buildTheme({
  tokens: read("tokens.css"),
  light: read("tokens-light.css"),
  context: [read("tokens-runtime.css"), read("terminal-tokens.css")],
});

const mode = process.argv.includes("--check") ? "check" : "write";
const target = relative(repoRoot, outputPath);

if (mode === "check") {
  let current = "";
  try {
    current = readFileSync(outputPath, "utf8");
  } catch {
    current = "";
  }
  if (current !== css) {
    console.error(`${target} is stale. Run \`make codegen\` and commit the result.`);
    process.exit(1);
  }
  console.log(`${target} is current.`);
} else {
  writeFileSync(outputPath, css);
  console.log(`Wrote ${target}.`);
}
