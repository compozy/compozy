import type { Browser, Locator, Page } from "@playwright/test";

import { openCommandPalette, switchWorkspace } from "./os-navigation";
import { browserLifecycleAgent } from "./os-shell-wm";
import type { BrowserRuntime, WorkspacePayload } from "./runtime";
import { osShellSelectors } from "./selectors";
import { expect } from "./test";
import { completeOnboardingIfPrompted } from "./workspace";

export async function prepareShell(page: Page, runtime: BrowserRuntime): Promise<WorkspacePayload> {
  await completeOnboardingIfPrompted(page);
  await expect(page.getByTestId("os-desktop")).toBeVisible();
  await page.getByRole("menuitem", { name: "Window", exact: true }).click();
  const closeWindow = page.getByTestId("os-menubar-command-window.close");
  await expect(closeWindow).toBeVisible();
  await expect(closeWindow).not.toContainText("requires an attached shell");
  await page.keyboard.press("Escape");
  const payload = await runtime.requestJSON<{ workspaces: WorkspacePayload[] }>("/api/workspaces");
  const workspace = runtime.seeded.workspace ?? payload.workspaces[0];
  if (!workspace) throw new Error("OS shell E2E requires one resolved workspace");
  await switchWorkspace(page, workspace.id, workspace.name);
  return workspace;
}

export async function prepareProjectShell(
  page: Page,
  runtime: BrowserRuntime
): Promise<WorkspacePayload> {
  const runtimeWorkspace = await prepareShell(page, runtime);
  const projectWorkspace = await addWorkspace(runtime, runtimeWorkspace.id, "primary");
  await switchWorkspace(page, projectWorkspace.id, projectWorkspace.name);
  return projectWorkspace;
}

export async function openPeerPage(browser: Browser, runtime: BrowserRuntime): Promise<Page> {
  const context = await browser.newContext({ viewport: { width: 1280, height: 720 } });
  const page = await context.newPage();
  await page.goto(runtime.url("/"), { waitUntil: "domcontentloaded" });
  await completeOnboardingIfPrompted(page);
  const payload = await runtime.requestJSON<{ workspaces: WorkspacePayload[] }>("/api/workspaces");
  const workspace = payload.workspaces[0];
  if (!workspace) throw new Error("OS shell peer E2E requires one resolved workspace");
  await switchWorkspace(page, workspace.id, workspace.name);
  return page;
}

export async function focusWindow(page: Page, win: ReturnType<Page["locator"]>) {
  const head = win.locator('[data-slot="os-window-head"]');
  const box = await head.boundingBox();
  if (!box) throw new Error("window head must have a visible bounding box before focusing");
  await page.mouse.click(box.x + box.width / 2, box.y + box.height / 2);
}

export async function requiredBox(locator: Locator): Promise<{
  x: number;
  y: number;
  width: number;
  height: number;
}> {
  const box = await locator.boundingBox();
  if (!box) throw new Error("the drag fixture needs a visible element");
  return box;
}

export async function boxCenter(locator: Locator): Promise<{ x: number; y: number }> {
  const box = await requiredBox(locator);
  return { x: box.x + box.width / 2, y: box.y + box.height / 2 };
}

/** Presses at `point` and moves past the drag threshold, leaving the button down. */
export async function startPointerDrag(page: Page, point: { x: number; y: number }): Promise<void> {
  await page.mouse.move(point.x, point.y);
  await page.mouse.down();
  await page.mouse.move(point.x + 8, point.y + 2, { steps: 4 });
}

export async function movePointer(page: Page, point: { x: number; y: number }): Promise<void> {
  await page.mouse.move(point.x, point.y, { steps: 12 });
}

/** The active desktop's tab IDs in rendered bar order. */
export async function barTabIds(page: Page): Promise<string[]> {
  return osShellSelectors(page).tabs.evaluateAll(tabs =>
    tabs.map(tab => (tab.getAttribute("data-testid") ?? "").replace(/^os-tab-/, ""))
  );
}

export async function assertDesktopPagerLayout(page: Page): Promise<void> {
  const pager = page.getByRole("navigation", { name: "Desktops" });
  const bar = page.getByRole("banner", { name: "System bar" });
  const dock = page.getByRole("navigation", { name: "Dock" });
  const desktopControls = pager.getByRole("button", { name: /^Desktop \d+ of \d+:/ });
  const [pagerBox, barBox, dockBox, firstBox, secondBox] = await Promise.all([
    pager.boundingBox(),
    bar.boundingBox(),
    dock.boundingBox(),
    desktopControls.nth(0).boundingBox(),
    desktopControls.nth(1).boundingBox(),
  ]);
  if (!pagerBox || !barBox || !dockBox || !firstBox || !secondBox) {
    throw new Error("desktop pager, topbar, and rail must expose measurable bounds");
  }
  const firstCenterY = firstBox.y + firstBox.height / 2;
  const secondCenterY = secondBox.y + secondBox.height / 2;
  const barCenterY = barBox.y + barBox.height / 2;
  const alignmentTolerance = Math.max(2, barBox.height * 0.1);

  // The pager is a row of dots in the topbar tray, clear of the left rail.
  expect(pagerBox.y).toBeGreaterThanOrEqual(barBox.y);
  expect(pagerBox.y + pagerBox.height).toBeLessThanOrEqual(barBox.y + barBox.height);
  expect(pagerBox.x).toBeGreaterThan(dockBox.x + dockBox.width);
  expect(firstBox.x + firstBox.width).toBeLessThanOrEqual(secondBox.x);
  expect(Math.abs(firstCenterY - secondCenterY)).toBeLessThanOrEqual(alignmentTolerance);
  expect(Math.abs(firstCenterY - barCenterY)).toBeLessThanOrEqual(alignmentTolerance);
}

export function escapeRegExp(value: string): string {
  return value.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
}

export async function createNamedSession(
  runtime: BrowserRuntime,
  workspaceId: string,
  name: string
) {
  return await createNamedSessionForAgent(runtime, workspaceId, name, browserLifecycleAgent);
}

export async function createNamedSessionForAgent(
  runtime: BrowserRuntime,
  workspaceId: string,
  name: string,
  agentName: string
) {
  const payload = await runtime.requestJSON<{
    session: { id: string; agent_name: string };
  }>("/api/sessions", {
    method: "POST",
    body: JSON.stringify({ agent_name: agentName, name, workspace: workspaceId }),
  });
  return payload.session;
}

export async function createShellAutomationJob(
  runtime: BrowserRuntime,
  name: string
): Promise<{ id: string; name: string }> {
  const payload = await runtime.requestJSON<{ job: { id: string; name: string } }>(
    "/api/automation/jobs",
    {
      method: "POST",
      body: JSON.stringify({
        agent_name: browserLifecycleAgent,
        enabled: true,
        fire_limit: { max: 12, window: "1h" },
        name,
        prompt: "OS shell window-controller E2E fixture.",
        retry: { strategy: "none", max_retries: 0, base_delay: "" },
        schedule: { mode: "cron", expr: "0 9 * * *" },
        scope: "global",
      }),
    }
  );
  return payload.job;
}

export async function createPaletteLoop(
  runtime: BrowserRuntime,
  workspaceId: string,
  name: string
): Promise<void> {
  const workspacePath = `/api/workspaces/${encodeURIComponent(workspaceId)}`;
  await runtime.requestJSON(`${workspacePath}/loops`, {
    method: "POST",
    body: JSON.stringify({
      definition: {
        apiVersion: "compozy.loop/v1",
        kind: "Loop",
        meta: {
          name,
          description: "Command palette direct-route fixture.",
          catalog: { category: "Testing" },
        },
        concurrency: "allow",
        contract: {
          goal: "Open one concrete loop from the command palette.",
          definition_of_done: "The loop is available in the workspace catalog.",
          stop_when: "nodes.finish.status == 'succeeded'",
          iteration_cap: 1,
          no_progress: { window: 2 },
          budget: { tokens: 0, wall_clock_sec: 0, on_exceeded: "halt" },
          terminal_states: ["done", "failed", "blocked", "exhausted", "stalled"],
        },
        graph: {
          nodes: [
            {
              id: "finish",
              class: "action",
              kind: "transform",
              params: { map: { ready: { value: true } } },
            },
          ],
          edges: [],
        },
        start: [{ kind: "http" }],
      },
    }),
  });
}

export async function sessionHistoryContains(
  runtime: BrowserRuntime,
  workspaceId: string,
  sessionId: string,
  expected: string
): Promise<boolean> {
  const history = await runtime.requestJSON<unknown>(
    `/api/workspaces/${encodeURIComponent(workspaceId)}/sessions/${encodeURIComponent(sessionId)}/history`
  );
  return JSON.stringify(history).includes(expected);
}

export async function addSecondWorkspace(
  runtime: BrowserRuntime,
  firstWorkspaceId: string
): Promise<WorkspacePayload> {
  return await addWorkspace(runtime, firstWorkspaceId, "second");
}

export async function addWorkspace(
  runtime: BrowserRuntime,
  excludedWorkspaceId: string,
  suffix: string
): Promise<WorkspacePayload> {
  if (!runtime.paths) throw new Error("workspace switch E2E requires launch-mode runtime paths");
  const rootDir = `${runtime.paths.homeDir}-os-shell-${suffix}-workspace`;
  const { mkdir } = await import("node:fs/promises");
  await mkdir(rootDir, { recursive: true });
  const workspace = await runtime.resolveWorkspace(rootDir);
  if (workspace.id === excludedWorkspaceId) {
    throw new Error("cross-workspace E2E setup must resolve a distinct workspace");
  }
  return workspace;
}

export type MenubarMenu = "CompozyOS" | "Session" | "Go" | "Window" | "Help";

/** Menubar triggers are `role="menuitem"` inside the shell's single menubar. */
export async function openMenu(page: Page, name: MenubarMenu): Promise<void> {
  const trigger = page.getByRole("menuitem", { name, exact: true });
  await trigger.click();
  const menuTestID = name === "CompozyOS" ? "os-menu-compozy" : `os-menu-${name.toLowerCase()}`;
  await expect(page.getByTestId(menuTestID)).toBeVisible();
  // A popup already closing is still visible: the trigger says whether the menu is open.
  await expect(trigger).toHaveAttribute("aria-expanded", "true");
}

/** Creates a session through Session > New session and resolves its id. */
export async function createSessionFromMenubar(page: Page): Promise<string> {
  await openMenu(page, "Session");
  await page.getByRole("menuitem", { name: /^New session/ }).click();
  const createDialog = page.getByTestId("session-create-dialog");
  await expect(createDialog).toBeVisible();
  await createDialog.getByTestId("session-create-mode-advanced").click();
  await createDialog.getByTestId("session-create-agent-select").click();
  await page.getByTestId(`agent-command-item-${browserLifecycleAgent}`).click();
  const created = page.waitForResponse(
    response =>
      response.request().method() === "POST" && new URL(response.url()).pathname === "/api/sessions"
  );
  await createDialog.getByTestId("session-create-submit").click();
  const response = await created;
  expect(response.ok()).toBeTruthy();
  const payload = (await response.json()) as { session?: { id?: string } };
  const sessionId = payload.session?.id ?? "";
  expect(sessionId).not.toBe("");
  await expect(createDialog).toHaveCount(0);
  return sessionId;
}

export async function openSessionsCatalog(page: Page): Promise<void> {
  await openMenu(page, "Session");
  await page.getByTestId("os-menubar-command-shell.sessions.toggle").click();
  await expect(page.getByTestId("os-sessions-modal")).toBeVisible();
}

export async function openSessionsCatalogFromPalette(
  page: Page,
  locale: "en" | "pt-BR" = "en"
): Promise<void> {
  const palette = await openCommandPalette(page);
  const search = palette.getByRole("combobox");
  await expect(search).toHaveAttribute("placeholder", locale === "pt-BR" ? "Buscar…" : "Search…");
  await search.fill(locale === "pt-BR" ? "Mostrar ou ocultar sessões" : "Toggle sessions");
  await palette.getByTestId("os-palette-command-shell.sessions.toggle").click();
  await expect(page.getByTestId("os-sessions-modal")).toBeVisible();
}
