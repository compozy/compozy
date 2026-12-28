import { defineConfig } from "@playwright/test";
import { join } from "node:path";

export default defineConfig({
  testDir: "./e2e/_electron",
  globalSetup: "./e2e/_electron/global-setup.ts",
  fullyParallel: false,
  forbidOnly: Boolean(process.env.CI),
  // oxlint-disable-next-line landmines/no-flake-masking -- CI reports each recovered flake (#1780) and the retry keeps the packaged-app lane available.
  retries: process.env.CI ? 1 : 0,
  workers: 1,
  // oxlint-disable-next-line landmines/no-flake-masking -- each test launches the packaged Electron app and its daemon, which the default 30 seconds do not cover.
  timeout: 90_000,
  expect: { timeout: 20_000 },
  outputDir: join("..", ".tmp", "playwright", "desktop-results"),
  reporter: [
    ["list"],
    ["json", { outputFile: join("..", ".tmp", "playwright", "playwright-desktop.json") }],
    ["html", { open: "never", outputFolder: join("..", ".tmp", "playwright", "desktop-report") }],
  ],
  use: { trace: "off", screenshot: "only-on-failure", video: "off" },
});
