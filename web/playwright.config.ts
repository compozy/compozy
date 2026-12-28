import { fileURLToPath } from "node:url";
import path from "node:path";

import { defineConfig, devices } from "@playwright/test";

import { parseWebE2EShard, selectWebE2EShardTestMatch } from "./e2e/lib/web-e2e-shard-plan";

const rootDir = path.dirname(fileURLToPath(import.meta.url));
const e2eDir = path.join(rootDir, "e2e");
const perfCensus = process.env.COMPOZY_E2E_PERF === "1";
const sharedTmpDir = path.resolve(rootDir, "..", ".tmp", "playwright");
const webShard = parseWebE2EShard(process.env.COMPOZY_E2E_WEB_SHARD);

export default defineConfig({
  testDir: "./e2e",
  testMatch: webShard ? selectWebE2EShardTestMatch(e2eDir, webShard) : ["**/*.spec.ts"],
  projects: [
    { name: "chromium", use: { deviceScaleFactor: 1 } },
    ...(!perfCensus
      ? [
          {
            name: "browser-retina",
            grep: /Browser start and Journal|Browser tab window|Streamed browser scale/,
            use: { deviceScaleFactor: 2 },
          },
        ]
      : []),
  ],
  fullyParallel: false,
  forbidOnly: Boolean(process.env.CI),
  // oxlint-disable-next-line landmines/no-flake-masking -- CI reports each recovered flake (#1780); the perf census runs without retries.
  retries: perfCensus ? 0 : process.env.CI ? 1 : 0,
  repeatEach: perfCensus ? 5 : 1,
  grep: perfCensus ? /@perf/ : undefined,
  grepInvert: perfCensus
    ? undefined
    : process.env.COMPOZY_E2E_NIGHTLY_REPORT === "1"
      ? /@perf/
      : /@nightly|@perf/,
  workers: 1,
  // Weighted duration sharding selects each shard's exact spec files via
  // `testMatch` above, so Playwright must not re-shard the selected subset.
  shard: null,
  // oxlint-disable-next-line landmines/no-flake-masking -- each test drives a real daemon and browser, which the default 30 seconds do not cover.
  timeout: 90_000,
  expect: {
    timeout: 20_000,
  },
  outputDir: path.join(sharedTmpDir, "test-results"),
  reporter: [
    ["list"],
    [
      "json",
      {
        outputFile: path.join(
          sharedTmpDir,
          process.env.COMPOZY_E2E_NIGHTLY_REPORT === "1"
            ? "playwright-nightly.json"
            : "playwright-web.json"
        ),
      },
    ],
    ["html", { open: "never", outputFolder: path.join(sharedTmpDir, "report") }],
  ],
  use: {
    ...devices["Desktop Chrome"],
    headless: process.env.PLAYWRIGHT_HEADFUL !== "1",
    // BrowserArtifactSession owns trace capture for scenario manifests.
    trace: "off",
    screenshot: "only-on-failure",
    video: "retain-on-failure",
  },
});
