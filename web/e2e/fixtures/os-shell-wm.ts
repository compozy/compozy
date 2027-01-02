import { execFile } from "node:child_process";
import path from "node:path";
import process from "node:process";
import { fileURLToPath } from "node:url";
import { promisify } from "node:util";

import type { Locator, Page } from "@playwright/test";

import { reloadDaemonServedPage } from "./navigation";
import type { BrowserRuntime } from "./runtime";
import { osShellSelectors } from "./selectors";
import { expect } from "./test";

const execFileAsync = promisify(execFile);

export const browserLifecycleAgent = "os-shell-agent";
export const windowManagerClientStorageKey = "compozy.window-manager.client-id";

const fixtureDir = path.resolve(
  path.dirname(fileURLToPath(import.meta.url)),
  "..",
  "..",
  "..",
  "internal",
  "testutil",
  "acpmock",
  "testdata"
);

const browserLifecycleFixture = path.join(fixtureDir, "os_shell_multi_session_fixture.json");
const permissionHardeningFixture = path.join(fixtureDir, "browser_session_hardening_fixture.json");

// Every OS shell journey runs on the daemon's shipped `tab` new-window policy.
export const osShellRuntimeOptions = {
  seed: {
    mockAgents: [
      {
        agentName: browserLifecycleAgent,
        fixtureAgent: "os-shell-multi-session-agent",
        fixturePath: browserLifecycleFixture,
      },
      {
        agentName: "permission-hardening-agent",
        fixtureAgent: "permission-hardening-agent",
        fixturePath: permissionHardeningFixture,
      },
    ],
  },
};

export interface WindowRoute {
  pathname: string;
  search: Record<string, unknown>;
}

export interface WindowManagerWindow {
  id: string;
  app: string;
  instance_key?: string;
  route: WindowRoute;
  nav_stack: WindowRoute[];
  desktop_id: string;
  tab_id: string;
}

export interface WindowManagerLayoutNode {
  id: string;
  kind: "leaf" | "split";
  window_id?: string;
  axis?: "horizontal" | "vertical";
  children?: WindowManagerLayoutNode[];
  weights?: number[];
}

export interface WindowManagerTab {
  id: string;
  pinned: boolean;
  root: WindowManagerLayoutNode;
}

export interface WindowManagerDesktop {
  id: string;
  name: string;
  order: number;
  tabs: WindowManagerTab[];
  active_tab_id: string;
}

export interface WindowManagerSnapshot {
  version: number;
  workspace_id: string;
  revision: number;
  desktops: WindowManagerDesktop[];
  windows: Record<string, WindowManagerWindow>;
  history: { undo: unknown[]; redo: unknown[] };
  overrides: Record<string, unknown>;
  updated_at: string;
}

export interface WindowManagerClientView {
  workspace_id: string;
  client_id: string;
  active_desktop_id: string;
  focused_window_id?: string;
  focus_order: string[];
  active_tab?: Record<string, string>;
}

export interface WindowManagerCommandResult {
  snapshot: WindowManagerSnapshot;
  applied: boolean;
  client?: WindowManagerClientView;
}

export interface SettingsRestartAction {
  operation_id: string;
  status: string;
  status_url: string;
}

export interface SettingsRestartStatus {
  status: string;
}

export type SplitPlacement = "left" | "right" | "top" | "bottom";

export function windowManagerPath(workspaceId: string): string {
  return `/api/workspaces/${encodeURIComponent(workspaceId)}/window-manager`;
}

export async function windowManagerSnapshot(
  runtime: BrowserRuntime,
  workspaceId: string
): Promise<WindowManagerSnapshot> {
  return await runtime.requestJSON<WindowManagerSnapshot>(windowManagerPath(workspaceId));
}

export async function executeWindowManagerCommand(
  runtime: BrowserRuntime,
  workspaceId: string,
  command: { commandId: string; payload: Record<string, unknown> },
  clientId?: string
): Promise<WindowManagerCommandResult> {
  const snapshot = await windowManagerSnapshot(runtime, workspaceId);
  return await runtime.requestJSON<WindowManagerCommandResult>(
    `${windowManagerPath(workspaceId)}/commands`,
    {
      method: "POST",
      body: JSON.stringify({
        workspace_id: workspaceId,
        command_id: command.commandId,
        expected_revision: snapshot.revision,
        ...(clientId ? { client_id: clientId } : {}),
        actor: { kind: "e2e", id: "os-shell" },
        origin: "web-e2e",
        payload: command.payload,
      }),
    }
  );
}

// Restore previous app IDs through the saved layout loader. New window commands accept registered apps only.
export async function importSavedWindows(
  runtime: BrowserRuntime,
  workspaceId: string,
  entries: readonly Pick<WindowManagerWindow, "id" | "app" | "route">[]
): Promise<WindowManagerSnapshot> {
  const layout = await windowManagerSnapshot(runtime, workspaceId);
  const desktop = layout.desktops[0];
  if (!desktop) throw new Error("The saved layout needs a desktop.");
  for (const entry of entries) {
    const tabId = "tab-" + entry.id;
    // An empty desktop has no active tab until it receives its first window.
    if (desktop.tabs.length === 0) desktop.active_tab_id = tabId;
    desktop.tabs.push({
      id: tabId,
      pinned: false,
      root: { id: "node-" + entry.id, kind: "leaf", window_id: entry.id },
    });
    layout.windows[entry.id] = { ...entry, desktop_id: desktop.id, tab_id: tabId, nav_stack: [] };
  }
  await executeWindowManagerCommand(runtime, workspaceId, {
    commandId: "layout.replace",
    payload: {
      document: {
        version: layout.version,
        workspace_id: workspaceId,
        desktops: layout.desktops,
        windows: layout.windows,
        overrides: layout.overrides,
      },
    },
  });
  return layout;
}

export async function windowManagerClient(
  runtime: BrowserRuntime,
  workspaceId: string,
  clientId: string
): Promise<WindowManagerClientView> {
  const payload = await runtime.requestJSON<{
    workspace_id: string;
    clients: WindowManagerClientView[];
  }>(`${windowManagerPath(workspaceId)}/clients`);
  const client = payload.clients.find(candidate => candidate.client_id === clientId);
  if (!client) throw new Error(`window-manager client ${clientId} is not registered`);
  return client;
}

export async function browserClientId(page: Page): Promise<string> {
  const clientId = await page.evaluate(
    key => window.sessionStorage.getItem(key)?.trim() ?? "",
    windowManagerClientStorageKey
  );
  if (!clientId) throw new Error("browser must publish a stable window-manager client ID");
  return clientId;
}

export function activeDesktop(page: Page, desktopId: string): Locator {
  return page.locator(`[data-desktop-id="${desktopId}"]`);
}

export async function currentRoute(page: Page): Promise<WindowRoute> {
  const url = new URL(page.url());
  return {
    pathname: url.pathname,
    search: Object.fromEntries(url.searchParams.entries()),
  };
}

export async function pollRestartStatus(
  runtime: BrowserRuntime,
  statusURL: string
): Promise<string> {
  try {
    return (await runtime.requestJSON<SettingsRestartStatus>(statusURL)).status;
  } catch {
    return "restarting";
  }
}

/** Restarts the daemon the way Settings does, and opens the desktop again. */
export async function restartRuntime(page: Page, runtime: BrowserRuntime): Promise<void> {
  const restart = await runtime.requestJSON<{ status_url: string }>(
    "/api/settings/actions/restart",
    { method: "POST", body: "{}" }
  );
  await expect
    .poll(async () => await pollRestartStatus(runtime, restart.status_url), { timeout: 45_000 })
    .toBe("ready");
  await reloadDaemonServedPage(page, runtime, "/", { readyTestId: "os-desktop" });
}

export async function routeWindowManagerStream(page: Page, initiallyBlocked: boolean) {
  let blocked = initiallyBlocked;
  await page.routeWebSocket("**/window-manager/stream**", async socket => {
    if (blocked) {
      await socket.close({ code: 1013, reason: "E2E stream blocked" });
      return;
    }
    socket.connectToServer();
  });
  return { unblock: () => (blocked = false) };
}

export async function runWindowManagerCLI(runtime: BrowserRuntime, args: string[]): Promise<void> {
  if (!runtime.paths) throw new Error("window-manager CLI E2E requires launch-mode runtime paths");
  await execFileAsync(runtime.paths.cliShim, [...args, "-o", "json"], {
    env: {
      ...process.env,
      COMPOZY_HOME: runtime.paths.homeDir,
      HOME: runtime.paths.operatorHomeDir,
    },
    maxBuffer: 10 * 1024 * 1024,
  });
}

/** `compozy window move`: a tab after the target's tab, or a split at the target's edge. */
export async function moveWindowFromCLI(
  runtime: BrowserRuntime,
  workspaceId: string,
  windowId: string,
  targetWindowId: string,
  placement: "tab" | SplitPlacement,
  desktopId = "desktop-default"
): Promise<void> {
  const snapshot = await windowManagerSnapshot(runtime, workspaceId);
  await runWindowManagerCLI(runtime, [
    "window",
    "move",
    "--workspace",
    workspaceId,
    "--revision",
    String(snapshot.revision),
    "--id",
    windowId,
    "--desktop",
    desktopId,
    "--target",
    targetWindowId,
    "--placement",
    placement,
  ]);
}

/** `compozy layout arrange`: the windows share one horizontal split tab. */
export async function arrangeSplitFromCLI(
  runtime: BrowserRuntime,
  workspaceId: string,
  desktopId: string,
  windowIds: readonly string[]
): Promise<void> {
  const snapshot = await windowManagerSnapshot(runtime, workspaceId);
  const args = [
    "layout",
    "arrange",
    "--workspace",
    workspaceId,
    "--revision",
    String(snapshot.revision),
    "--desktop",
    desktopId,
  ];
  for (const windowId of windowIds) args.push("--window", windowId);
  args.push("--arrangement", "horizontal");
  await runWindowManagerCLI(runtime, args);
}

/** Moves `windowId` out of its tab into a split at `placement` of `targetWindowId`. */
export async function splitWindowBeside(
  runtime: BrowserRuntime,
  workspaceId: string,
  windowId: string,
  targetWindowId: string,
  placement: SplitPlacement
): Promise<void> {
  const snapshot = await windowManagerSnapshot(runtime, workspaceId);
  const destination = snapshot.windows[targetWindowId]?.desktop_id;
  if (!destination) throw new Error(`window ${targetWindowId} has no desktop`);
  await executeWindowManagerCommand(runtime, workspaceId, {
    commandId: "window.move",
    payload: {
      window_id: windowId,
      destination_desktop_id: destination,
      target_window_id: targetWindowId,
      placement,
      move_group: false,
    },
  });
}

/** Moves the first seam of the split holding `windowId` by `delta` of the split's extent. */
export async function resizeSplitOf(
  runtime: BrowserRuntime,
  workspaceId: string,
  windowId: string,
  delta: number
): Promise<void> {
  const snapshot = await windowManagerSnapshot(runtime, workspaceId);
  const split = splitHoldingWindow(snapshot, windowId);
  if (!split) throw new Error(`window ${windowId} is not in a split`);
  await executeWindowManagerCommand(runtime, workspaceId, {
    commandId: "layout.resize",
    payload: { split_id: split.id, boundary_index: 0, delta },
  });
}

/**
 * Creates opaque window identities through the real command endpoint. Test
 * fixtures must never infer IDs from `app`, because multi-instance apps and
 * reopened tabs deliberately share the same app identity. Without a client the
 * tabs land in the bar but no client's active tab changes.
 */
let tabFixtureSequence = 0;

export async function openFixtureWindows(
  runtime: BrowserRuntime,
  workspaceId: string,
  apps: readonly string[],
  clientId?: string
): Promise<string[]> {
  const batch = ++tabFixtureSequence;
  const ids: string[] = [];
  for (const [index, app] of apps.entries()) {
    const id = `e2e-tab-b${batch}-${app}-${index}`;
    await executeWindowManagerCommand(
      runtime,
      workspaceId,
      {
        commandId: "window.open",
        payload: {
          window: {
            id,
            app,
            route: { pathname: app === "dashboard" ? "/" : `/${app}`, search: {} },
            desktop_id: "desktop-default",
          },
        },
      },
      clientId
    );
    ids.push(id);
  }
  return ids;
}

export async function openSessionWindowInAuthority(
  runtime: BrowserRuntime,
  workspaceId: string,
  session: { id: string; agent_name: string }
): Promise<string> {
  const id = `e2e-tab-session-${session.id}`;
  await executeWindowManagerCommand(runtime, workspaceId, {
    commandId: "window.open",
    payload: {
      window: {
        id,
        app: "session",
        instance_key: session.id,
        route: {
          pathname: `/agents/${encodeURIComponent(session.agent_name)}/sessions/${encodeURIComponent(session.id)}`,
          search: {},
        },
        desktop_id: "desktop-default",
      },
    },
  });
  return id;
}

/** Activates the tab holding `windowId` by clicking it in the bar. */
export async function showTab(
  page: Page,
  runtime: BrowserRuntime,
  workspaceId: string,
  windowId: string
): Promise<void> {
  const tabId = tabForWindow(await windowManagerSnapshot(runtime, workspaceId), windowId)?.id;
  if (!tabId) throw new Error(`window ${windowId} is in no tab`);
  const tab = osShellSelectors(page).tab(tabId);
  await tab.click();
  await expect(tab).toHaveAttribute("aria-selected", "true");
}

export function nodeWindowIds(node: WindowManagerLayoutNode): string[] {
  if (node.kind === "leaf") return node.window_id ? [node.window_id] : [];
  return (node.children ?? []).flatMap(nodeWindowIds);
}

export function tabForWindow(
  snapshot: WindowManagerSnapshot,
  windowId: string
): WindowManagerTab | null {
  for (const desktop of snapshot.desktops) {
    const tab = desktop.tabs.find(candidate => nodeWindowIds(candidate.root).includes(windowId));
    if (tab) return tab;
  }
  return null;
}

export function desktopTabIds(snapshot: WindowManagerSnapshot, desktopId: string): string[] {
  const desktop = snapshot.desktops.find(candidate => candidate.id === desktopId);
  if (!desktop) throw new Error(`desktop ${desktopId} is missing from authority`);
  return desktop.tabs.map(tab => tab.id);
}

/** The innermost split node whose children hold `windowId`. */
export function splitHoldingWindow(
  snapshot: WindowManagerSnapshot,
  windowId: string
): WindowManagerLayoutNode | null {
  const visit = (node: WindowManagerLayoutNode): WindowManagerLayoutNode | null => {
    if (node.kind !== "split") return null;
    for (const child of node.children ?? []) {
      const nested = visit(child);
      if (nested) return nested;
    }
    return (node.children ?? []).some(
      child => child.kind === "leaf" && child.window_id === windowId
    )
      ? node
      : null;
  };
  const tab = tabForWindow(snapshot, windowId);
  return tab ? visit(tab.root) : null;
}
