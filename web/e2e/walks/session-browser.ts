import { execFile } from "node:child_process";
import { promisify } from "node:util";

import type { Locator, Page } from "@playwright/test";

import type { BrowserRuntime } from "../fixtures/runtime";
import { buildLaunchRuntimeEnv } from "../fixtures/runtime-helpers";
import { ensureProjectWorkspace } from "../fixtures/workspace";
import { repoRoot } from "./browser-steps";

const execFileAsync = promisify(execFile);

/** The fields of an open page that the walks compare. */
export interface OpenBrowserTab {
  tab_id: string;
  title: string;
  url: string;
  browser_profile: string;
  home_session_id: string;
  vault_tainted: boolean;
  group?: { key: string; label: string };
  control: { owner: string; login_req_id?: string };
}

export async function openWalkProject(page: Page, runtime: BrowserRuntime): Promise<string> {
  await ensureProjectWorkspace(page, runtime);
  if (!runtime.paths) throw new Error("A Browser walk requires a launch-mode runtime.");
  return (await runtime.resolveWorkspace(runtime.paths.workspaceDir)).id;
}

/** The Browser button in the header of a session. Its name has the count and the agents. */
export function browserButton(sessionWindow: Locator): Locator {
  return sessionWindow.getByRole("button", { name: /^Browser(?:,|$)/ });
}

export async function openBrowserTabs(
  runtime: BrowserRuntime,
  workspaceId: string
): Promise<OpenBrowserTab[]> {
  const { tabs } = await runtime.requestJSON<{ tabs?: OpenBrowserTab[] }>(
    `/api/workspaces/${workspaceId}/browsers`
  );
  return tabs ?? [];
}

export async function browserTab(
  runtime: BrowserRuntime,
  workspaceId: string,
  tabId: string
): Promise<OpenBrowserTab> {
  return runtime.requestJSON(`/api/workspaces/${workspaceId}/browsers/${tabId}`);
}

/** Opens a page as the operator, in the Browser of a session or in the workspace Browser. */
export async function openOperatorTab(
  runtime: BrowserRuntime,
  workspaceId: string,
  page: { url: string; session_id?: string; ephemeral?: boolean }
): Promise<string> {
  const { tab_id } = await runtime.requestJSON<{ tab_id: string }>(
    `/api/workspaces/${workspaceId}/browsers`,
    { method: "POST", body: JSON.stringify(page) }
  );
  return tab_id;
}

/** Runs `compozy` against the daemon of the walk and returns its JSON output. */
export async function runCompozy<T>(runtime: BrowserRuntime, ...args: string[]): Promise<T> {
  if (!runtime.paths) throw new Error("A Browser walk requires a launch-mode runtime.");
  const { stdout } = await execFileAsync(runtime.paths.cliShim, args, {
    // Without this environment, a daemon that starts here serves the Web of its embedded release.
    env: buildLaunchRuntimeEnv(repoRoot, {
      ...process.env,
      COMPOZY_HOME: runtime.paths.homeDir,
      HOME: runtime.paths.operatorHomeDir,
    }),
    maxBuffer: 10 * 1024 * 1024,
    // The process limit, as in the restart suites. It is not a limit of an observation.
    timeout: 90_000,
  });
  return JSON.parse(stdout) as T;
}

export const stopDaemon = (runtime: BrowserRuntime) =>
  runCompozy<unknown>(runtime, "daemon", "stop", "-o", "json");
export const startDaemon = (runtime: BrowserRuntime) =>
  runCompozy<unknown>(runtime, "daemon", "start", "-o", "json");
