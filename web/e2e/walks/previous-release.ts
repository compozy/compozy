import { execFile } from "node:child_process";
import { mkdir, readdir, rm } from "node:fs/promises";
import path from "node:path";
import { promisify } from "node:util";

import { expect, type Page } from "@playwright/test";

import { startBrowserAgent, type BrowserAgent } from "../fixtures/browser-agent";
import { switchWorkspace } from "../fixtures/os-navigation";
import {
  executeWindowManagerCommand,
  tabForWindow,
  windowManagerSnapshot,
  type WindowManagerSnapshot,
} from "../fixtures/os-shell-wm";
import type { BrowserRuntime } from "../fixtures/runtime";
import { prependPath } from "../fixtures/runtime-helpers";
import { completeOnboardingIfPrompted } from "../fixtures/workspace";

import { launchPaths, stopDaemon } from "./browser-steps";

const execFileAsync = promisify(execFile);

export type PreviousRelease = "v0.8.13" | "v0.8.14";

/**
 * The workflow builds each release from the commit of its tag. The published binary requires an
 * account, and a walk has no credentials. The web app of the same commit is beside the command.
 */
function previousBinary(release: PreviousRelease): string {
  const variable = `COMPOZY_WALK_${release.replaceAll(".", "_")}`;
  const binary = process.env[variable];
  if (!binary) throw new Error(`${variable} must name the ${release} command.`);
  return binary;
}

async function runPrevious(
  runtime: BrowserRuntime,
  release: PreviousRelease,
  ...args: string[]
): Promise<void> {
  const binary = previousBinary(release);
  const { cliShim, homeDir, operatorHomeDir, workspaceDir } = launchPaths(runtime);
  await execFileAsync(binary, [...args, "-o", "json"], {
    cwd: workspaceDir,
    env: {
      ...process.env,
      COMPOZY_E2E_CLI_BIN: binary,
      COMPOZY_HOME: homeDir,
      HOME: operatorHomeDir,
      COMPOZY_WEB_DIST_DIR: path.join(path.dirname(binary), "web", "dist"),
      PATH: prependPath(path.dirname(cliShim), process.env.PATH),
    },
    maxBuffer: 1024 * 1024,
    timeout: 90_000,
  });
}

/**
 * Starts a previous release on the isolated home of this test. The fixture already gave that home
 * the schema of this branch, so only the settings, the agents and the commands stay.
 */
export async function startPreviousRelease(
  page: Page,
  runtime: BrowserRuntime,
  release: PreviousRelease = "v0.8.14"
) {
  const { homeDir, workspaceDir } = launchPaths(runtime);
  await stopDaemon(runtime);
  const kept = new Set(["config.toml", "agents", "bin"]);
  for (const entry of await readdir(homeDir)) {
    if (!kept.has(entry)) await rm(path.join(homeDir, entry), { recursive: true, force: true });
  }
  await mkdir(path.join(homeDir, "logs"), { recursive: true });
  await runPrevious(runtime, release, "daemon", "start");
  const workspace = await runtime.resolveWorkspace(workspaceDir);
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto(runtime.url("/"), { waitUntil: "domcontentloaded" });
  await completeOnboardingIfPrompted(page);
  await switchWorkspace(page, workspace.id, workspace.name);
  return workspace;
}

export const stopPreviousRelease = (
  runtime: BrowserRuntime,
  release: PreviousRelease = "v0.8.14"
) => runPrevious(runtime, release, "daemon", "stop");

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

/**
 * Opens Journal in its own window, as its button did in v0.8.14. A link to Journal replaces the
 * page of the Browser window that was used last.
 */
export async function openPreviousJournal(
  runtime: BrowserRuntime,
  workspaceId: string,
  desktopId: string
): Promise<string> {
  const id = "walk-journal";
  await executeWindowManagerCommand(runtime, workspaceId, {
    commandId: "window.open",
    payload: {
      window: {
        id,
        app: "browser",
        instance_key: `local:${workspaceId}:journal`,
        route: { pathname: "/browser/journal", search: {} },
        desktop_id: desktopId,
      },
    },
  });
  return id;
}

/** The daemon saves the active window of a desktop after two seconds without a change. */
export async function waitForSavedActiveWindow(
  runtime: BrowserRuntime,
  workspaceId: string,
  windowId: string
): Promise<void> {
  await expect
    .poll(async () => {
      const snapshot = await windowManagerSnapshot(runtime, workspaceId);
      const tab = tabForWindow(snapshot, windowId);
      return tab !== null && snapshot.desktops.some(desktop => desktop.active_tab_id === tab.id);
    })
    .toBe(true);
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
