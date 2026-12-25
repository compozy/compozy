import { execFileSync } from "node:child_process";
import { readdirSync, readFileSync } from "node:fs";
import { dirname, join, relative, resolve } from "node:path";

import { describe, expect, it } from "vitest";

const DESKTOP_ROOT = resolve(__dirname, "../..");
const REPO_ROOT = resolve(DESKTOP_ROOT, "..");

/**
 * Exact repository paths outside `desktop/` that fast-lane desktop checks
 * (`make desktop-lint`, `make desktop-test`, `make desktop-build`) read.
 * Any new external dependency must be added both here and in
 * `scripts/ci-changes.sh` so PR change selection stays fail-closed.
 */
const ALLOWED_EXTERNAL_PATHS = new Set([
  "packages/ui/src/tokens.css",
  "packages/ui/src/tokens-light.css",
  "packages/client-core/src/identity/agent-avatar-tones.ts",
  "packages/ui/src",
  "packages/brand/public/brand",
]);

const CLASSIFIED_DESKTOP_FILES = [
  "packages/ui/src/tokens.css",
  "packages/ui/src/tokens-light.css",
  "packages/client-core/src/identity/agent-avatar-tones.ts",
  "packages/brand/public/brand/png/compozy-symbol-192.png",
  "packages/brand/public/brand/visuals/horizon-1280.jpg",
];

function listSourceFiles(dir: string): string[] {
  const results: string[] = [];
  for (const entry of readdirSync(dir, { withFileTypes: true })) {
    const full = join(dir, entry.name);
    if (entry.isDirectory()) {
      if (entry.name === "node_modules" || entry.name === "dist" || entry.name === ".artifacts") {
        continue;
      }
      results.push(...listSourceFiles(full));
    } else if (/\.(ts|tsx|mts|cts|js|mjs|cjs)$/u.test(entry.name)) {
      results.push(full);
    }
  }
  return results;
}

function normalizePosix(pathValue: string): string {
  return pathValue.replaceAll("\\", "/");
}

function collectEscapingPaths(filePath: string): string[] {
  const content = readFileSync(filePath, "utf8");
  const escaped: string[] = [];
  const fileDir = dirname(filePath);

  // Match static ESM/CJS imports and string literals containing `../` segments.
  for (const match of content.matchAll(/["'](\.\.[^"']+)["']/gu)) {
    const raw = match[1];
    if (!raw || raw.includes("${")) continue;
    const candidate = resolve(fileDir, raw);
    const relFromDesktop = normalizePosix(relative(DESKTOP_ROOT, candidate));
    if (relFromDesktop === ".." || relFromDesktop.startsWith("../")) {
      const relFromRepo = normalizePosix(relative(REPO_ROOT, candidate));
      if (!relFromRepo.startsWith("../")) {
        const normalized =
          relFromRepo.endsWith(".ts") ||
          relFromRepo.endsWith(".css") ||
          relFromRepo === "packages/ui/src"
            ? relFromRepo
            : `${relFromRepo}.ts`;
        escaped.push(normalized);
      }
    }
  }

  // Match join(root, "..", ...) calls used by build-main.ts and boot-assets.ts.
  for (const match of content.matchAll(/join\(\s*root\s*,\s*["']\.\.["']\s*,([^)]+)\)/gu)) {
    const rest = match[1];
    if (!rest) continue;
    const segments = [...rest.matchAll(/["']([^"']+)["']/gu)]
      .map(part => part[1])
      .filter((part): part is string => Boolean(part));
    if (segments.length > 0) {
      escaped.push(segments.join("/"));
    }
  }

  return escaped;
}

describe("Desktop fast-lane external CI inputs", () => {
  it("Should only read allowlisted paths outside desktop/ in fast-lane code and tests", () => {
    const files = [
      ...listSourceFiles(join(DESKTOP_ROOT, "src")),
      ...listSourceFiles(join(DESKTOP_ROOT, "scripts")),
      ...listSourceFiles(join(DESKTOP_ROOT, "pages")),
    ];
    const violations: string[] = [];

    for (const file of files) {
      if (file === __filename) continue;
      const relFile = normalizePosix(relative(REPO_ROOT, file));
      for (const externalPath of collectEscapingPaths(file)) {
        if (!ALLOWED_EXTERNAL_PATHS.has(externalPath)) {
          violations.push(`${relFile} -> ${externalPath}`);
        }
      }
    }

    expect(violations).toEqual([]);
  });

  it("Should classify every allowlisted external desktop input as desktop in ci-changes.sh", () => {
    if (process.platform === "win32") return;
    const script = join(REPO_ROOT, "scripts", "ci-changes.sh");
    for (const externalFile of CLASSIFIED_DESKTOP_FILES) {
      const output = execFileSync("bash", [script, "--classify", externalFile], {
        cwd: REPO_ROOT,
        encoding: "utf8",
      }).trim();
      expect(output.split(/\s+/u)).toContain("desktop");
    }
  });
});
