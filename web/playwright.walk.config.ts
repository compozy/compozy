import path from "node:path";
import { fileURLToPath } from "node:url";

import { defineConfig } from "@playwright/test";

import base from "./playwright.config";

const rootDir = path.dirname(fileURLToPath(import.meta.url));

/** QA walks of the Browser scenarios. They run on a branch that never enters the base. */
export default defineConfig({
  ...base,
  testDir: "./e2e/walks",
  testMatch: ["**/*.walk.ts"],
  projects: [{ name: "walk", use: { deviceScaleFactor: 1 } }],
  // A walk shows the first result. A second attempt would hide a slow or an unstable step.
  retries: 0,
  // Walks wait for real product timers, so only the whole walk has a long limit.
  timeout: 600_000,
  reporter: [["list"]],
  outputDir: path.resolve(rootDir, "../.tmp/playwright/walk-results"),
});
