import { execFile } from "node:child_process";
import { mkdir, readdir, rm } from "node:fs/promises";
import path from "node:path";
import { promisify } from "node:util";

import type { Page } from "@playwright/test";

import { startBrowserAgent, type BrowserAgent } from "../fixtures/browser-agent";
import { switchWorkspace } from "../fixtures/os-navigation";
import {
  executeWindowManagerCommand,
  windowManagerSnapshot,
  type WindowManagerSnapshot,
} from "../fixtures/os-shell-wm";
import type { BrowserRuntime } from "../fixtures/runtime";
import { prependPath } from "../fixtures/runtime-helpers";
import { completeOnboardingIfPrompted } from "../fixtures/workspace";

import { launchPaths, stopDaemon } from "./browser-steps";

const execFileAsync = promisify(execFile);

/** The workflow downloads the published v0.8.14 and verifies its checksum. */
function previousBinary(): string {
  const binary = process.env.COMPOZY_WALK_PREVIOUS_BIN;
  if (!binary) throw new Error("COMPOZY_WALK_PREVIOUS_BIN must name the v0.8.14 command.");
  return binary;
}

/** The previous command serves its own web app, so the repository build must not replace it. */
async function runPrevious(runtime: BrowserRuntime, ...args: string[]): Promise<void> {
  const { cliShim, homeDir, operatorHomeDir, workspaceDir } = launchPaths(runtime);
  const { COMPOZY_WEB_DIST_DIR: _webDist, ...inherited } = process.env;
  await execFileAsync(previousBinary(), [...args, "-o", "json"], {
    cwd: workspaceDir,
    env: {
      ...inherited,
      COMPOZY_E2E_CLI_BIN: previousBinary(),
      COMPOZY_HOME: homeDir,
      HOME: operatorHomeDir,
      PATH: prependPath(path.dirname(cliShim), process.env.PATH),
    },
    maxBuffer: 1024 * 1024,
    timeout: 90_000,
  });
}

/**
 * Starts v0.8.14 on the isolated home of this test. The fixture already gave that home the schema of
 * this branch, so only the settings, the agents and the commands stay.
 */
export async function startPreviousRelease(page: Page, runtime: BrowserRuntime) {
  const { homeDir, workspaceDir } = launchPaths(runtime);
  await stopDaemon(runtime);
  const kept = new Set(["config.toml", "agents", "bin"]);
  for (const entry of await readdir(homeDir)) {
    if (!kept.has(entry)) await rm(path.join(homeDir, entry), { recursive: true, force: true });
  }
  await mkdir(path.join(homeDir, "logs"), { recursive: true });
  await runPrevious(runtime, "daemon", "start");
  const workspace = await runtime.resolveWorkspace(workspaceDir);
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto(runtime.url("/"), { waitUntil: "domcontentloaded" });
  await completeOnboardingIfPrompted(page);
  await switchWorkspace(page, workspace.id, workspace.name);
  return workspace;
}

export const stopPreviousRelease = (runtime: BrowserRuntime) =>
  runPrevious(runtime, "daemon", "stop");

/** Each page had its own window in v0.8.14. Its link opens that window, or shows it again. */
export async function showPreviousPage(
  page: Page,
  runtime: BrowserRuntime,
  workspaceId: string,
  route: string
): Promise<string> {
  await page.goto(runtime.url(`/browser/${route}`), { waitUntil: "domcontentloaded" });
  const surface = page.locator('[data-slot="os-window-surface"][data-app="browser"][data-shown]');
  await surface.first().waitFor();
  const deadline = Date.now() + 20_000;
  while (Date.now() < deadline) {
    const id = browserWindowOn(await windowManagerSnapshot(runtime, workspaceId), route);
    if (id) return id;
    await page.waitForTimeout(100);
  }
  throw new Error(`v0.8.14 opened no window for /browser/${route}.`);
}

/** The window that shows this Browser route. */
export const browserWindowOn = (snapshot: WindowManagerSnapshot, route: string) =>
  Object.values(snapshot.windows).find(
    window => window.app === "browser" && window.route.pathname === `/browser/${route}`
  )?.id;

export const pinWindow = (
  runtime: BrowserRuntime,
  workspaceId: string,
  windowId: string,
  pinned: boolean
) =>
  executeWindowManagerCommand(runtime, workspaceId, {
    commandId: "window.pin",
    payload: { window_id: windowId, pinned },
  });

export async function startPreviousAgent(
  page: Page,
  runtime: BrowserRuntime,
  workspaceId: string,
  agentName: string
): Promise<BrowserAgent> {
  return startBrowserAgent(page, runtime, workspaceId, agentName, { name: "Review the shop" });
}
