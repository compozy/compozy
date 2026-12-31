import { randomUUID } from "node:crypto";
import { writeFile } from "node:fs/promises";
import path from "node:path";
import { fileURLToPath } from "node:url";

import type { APIResponse, Locator, Page, Request, Route, TestInfo } from "@playwright/test";

import type { SessionPayload } from "@/systems/session/types";

import {
  attachPicture,
  chooseTheme,
  MAP_STYLES,
  mapInStyle,
  pickMapStyle,
  serveTwoComputers,
} from "../fixtures/fleet-map";
import { reloadDaemonServedPage } from "../fixtures/navigation";
import { appWindow, sessionWindow, setGlobalScope } from "../fixtures/os-navigation";
import type { BrowserRuntime, WorkspacePayload } from "../fixtures/runtime";
import { runBrowserRuntimeCLIJSON } from "../fixtures/scenario-contracts";
import { seedSessionsBoard } from "../fixtures/sessions-board";
import { expect, test } from "../fixtures/test";
import { ensureProjectWorkspace } from "../fixtures/workspace";

// Invariant: the session window switches between List and the Sessions board, whose
// columns are the daemon's board_column reads with facets.board counts; cards open
// their session in a drawer over the live board (#1052) that Escape closes back to the
// card, Back reopens, a reload restores, and "Open full session" turns into List; columns
// page by 50; archived sessions live in the Archive bar; child sessions start hidden, link
// to their parent once shown (E2E-005..E2E-007); cards multi-select and run the List's bulk
// verbs against the daemon (E2E-008). In List, annotated child sessions fold under their lead
// with the catalog's group summary, and an unfolded branch survives a reload (E2E-003). The third
// view is the map of all computers. It keeps its style in a reload, and the keyboard changes the
// view and the style and opens a session (agent-reach E2E-003).
// Owner: public session window + daemon catalog. Durable rows come from the store
// seeder; mapping rules and rendering states are owned by the Vitest suites.
// Use the blank page fixture: the seeder restarts the daemon, so loading the app
// before seeding races its module downloads. openBoardPage owns the first navigation.

const agentName = "browser-lifecycle-agent";
const fixturePath = path.resolve(
  path.dirname(fileURLToPath(import.meta.url)),
  "../../../internal/testutil/acpmock/testdata/browser_session_lifecycle_fixture.json"
);

test.use({
  runtimeOptions: {
    seed: { mockAgents: [{ fixturePath, fixtureAgent: agentName }] },
  },
});

type BoardColumn = "needs_you" | "working" | "waiting" | "in_review" | "done";
const COLUMN_LABELS: Record<BoardColumn, string> = {
  needs_you: "Needs you",
  working: "Working",
  waiting: "Waiting",
  in_review: "In review",
  done: "Done",
};

async function resolveWorkspace(runtime: BrowserRuntime): Promise<WorkspacePayload> {
  const workspace =
    runtime.seeded.workspace ??
    (runtime.paths?.workspaceDir
      ? await runtime.resolveWorkspace(runtime.paths.workspaceDir)
      : null);
  if (!workspace) throw new Error("Sessions board walk requires a seeded workspace");
  return workspace;
}

async function boardFacets(
  runtime: BrowserRuntime,
  workspaceId: string,
  children: "include" | "exclude" = "include"
): Promise<Record<BoardColumn, number>> {
  const payload = await runtime.requestJSON<{ facets: { board: Record<BoardColumn, number> } }>(
    `/api/sessions/facets?workspace_id=${encodeURIComponent(workspaceId)}&children=${children}`
  );
  return payload.facets.board;
}

/**
 * Opens a session window for `sessionId` through the window-manager authority. The open carries
 * no client, so it lands as a tab after the desktop's default tab without activating it.
 */
async function openSessionWindow(
  runtime: BrowserRuntime,
  workspaceId: string,
  sessionId: string
): Promise<string> {
  const windowId = `e2e-board-${sessionId}`;
  const base = `/api/workspaces/${encodeURIComponent(workspaceId)}/window-manager`;
  const snapshot = await runtime.requestJSON<{ revision: number }>(base);
  await runtime.requestJSON(`${base}/commands`, {
    method: "POST",
    body: JSON.stringify({
      workspace_id: workspaceId,
      command_id: "window.open",
      expected_revision: snapshot.revision,
      actor: { kind: "e2e", id: "sessions-board" },
      origin: "web-e2e",
      payload: {
        window: {
          id: windowId,
          app: "session",
          instance_key: sessionId,
          route: {
            pathname: `/agents/${encodeURIComponent(agentName)}/sessions/${encodeURIComponent(sessionId)}`,
            search: {},
          },
          desktop_id: "desktop-default",
        },
      },
    }),
  });
  return windowId;
}

/**
 * A live session the window can show: seeded rows are catalog-only, so the
 * by-id read a session window resolves would retire a window pointed at one.
 */
async function createLiveSession(runtime: BrowserRuntime, workspaceId: string, name: string) {
  const { session } = await runtime.requestJSON<{ session: { id: string } }>("/api/sessions", {
    method: "POST",
    body: JSON.stringify({ agent_name: agentName, name, workspace: workspaceId }),
  });
  await expect
    .poll(async () => {
      const result = await runtime.requestJSON<{ session: { state: string } }>(
        `/api/workspaces/${workspaceId}/sessions/${session.id}`
      );
      return result.session.state;
    })
    .toBe("active");
  return session.id;
}

async function openBoardPage(page: Page, runtime: BrowserRuntime, sessionId: string) {
  const workspace = await resolveWorkspace(runtime);
  await reloadDaemonServedPage(page, runtime, "/", { readyTestId: "os-desktop" });
  await ensureProjectWorkspace(page, runtime);
  const windowId = await openSessionWindow(runtime, workspace.id, sessionId);
  // A client-less open does not change the tab this client is looking at; activate it.
  await page
    .getByTestId("os-tab-bar")
    .locator(`[role="tab"][data-lead-window-id="${windowId}"]`)
    .click();
  // The window surface holds both its head (topbar) and its body.
  const frame = sessionWindow(page, sessionId);
  await expect(frame).toBeVisible();
  return { workspace, frame, windowId };
}

async function switchToKanban(frame: Locator) {
  const toggle = frame.getByRole("group", { name: "View" });
  await toggle.getByRole("button", { name: "Kanban" }).click();
  await expect(frame.getByTestId("sessions-board")).toBeVisible();
}

/** Opens View options; its menu renders outside the window frame. */
async function openHideChildren(page: Page, frame: Locator): Promise<Locator> {
  await frame.getByTestId("sessions-board-view-options-trigger").click();
  return page.getByTestId("sessions-board-hide-children");
}

function column(frame: Locator, id: BoardColumn): Locator {
  return frame.getByTestId(`sessions-board-column-${id}`);
}

async function expectColumnCounts(frame: Locator, counts: Record<BoardColumn, number>) {
  for (const id of Object.keys(COLUMN_LABELS) as BoardColumn[]) {
    const label = `${COLUMN_LABELS[id]}, ${counts[id]} ${counts[id] === 1 ? "session" : "sessions"}`;
    await expect(frame.getByRole("region", { name: label })).toBeVisible();
  }
}

async function captureSessionRows(
  page: Page,
  info: TestInfo,
  surface: "board" | "list",
  target: Locator
) {
  for (const width of [2560, 320]) {
    await page.setViewportSize({ width, height: width === 320 ? 800 : 1440 });
    if (width === 320 && surface === "list") {
      const toggle = page.getByTestId("session-sidebar-toggle");
      await expect(toggle).toBeVisible();
      await expect(target).toBeHidden();
      await toggle.click();
    }
    await expect(target).toBeVisible();
    await target.scrollIntoViewIfNeeded();
    for (const theme of ["dark", "light"]) {
      await page.evaluate(async value => {
        document.documentElement.classList.toggle("dark", value === "dark");
        document.documentElement.dataset.theme = value;
        await document.fonts.ready;
      }, theme);
      if (surface === "board") {
        await expect(target).toBeInViewport({ ratio: 1 });
        await expect(target.getByText("Background task", { exact: true })).toBeInViewport({
          ratio: 1,
        });
        await expect(target.getByText("Review notes", { exact: true })).toBeInViewport({
          ratio: 1,
        });
      }
      await page.screenshot({
        animations: "disabled",
        path: info.outputPath(`session-rows-${surface}-${theme}-${width}.png`),
      });
    }
  }
  await page.setViewportSize({ width: 1600, height: 1000 });
}

test.describe("Session progress", () => {
  const message = "Inspect ten files";
  test.use({
    viewport: { width: 1600, height: 1000 },
    runtimeOptions: async ({ browserName: _browserName }, use, info) => {
      const fixturePath = info.outputPath("session-rows.json");
      const tools = Array.from({ length: 10 }, (_, index) => [
        {
          kind: "tool_call",
          tool_call_id: `file-${index}`,
          title: `Inspect file ${index + 1}`,
          tool_kind: "read",
        },
        { kind: "driver_control", driver_control: { action: "delay", delay_ms: 1_200 } },
      ]).flat();
      // Start the ten tools only after both running cards and their counts have loaded.
      const turns = [
        {
          name: "background",
          match: { turn_source: "user", user_text: "Hold the other row" },
          steps: [
            {
              kind: "tool_call",
              tool_call_id: "background",
              title: "Review notes",
              tool_kind: "read",
            },
            { kind: "driver_control", driver_control: { action: "block_until_cancel" } },
          ],
        },
        {
          name: "progress",
          match: { turn_source: "user", user_text: message },
          steps: [
            { kind: "driver_control", driver_control: { action: "wait_for_steer" } },
            ...tools,
            {
              kind: "native_tool_call",
              tool_id: "compozy__clarify",
              tool_call_id: "review",
              raw_input: { question: "Which file should I edit?", choices: ["First", "Last"] },
            },
          ],
        },
      ];
      await writeFile(
        fixturePath,
        JSON.stringify({
          version: 2,
          agents: [
            {
              name: agentName,
              provider: "acpmock",
              permissions: "approve-all",
              // Release the driver without a second user-message event during the measured turn.
              steer_outcome: "pending_injection",
              turns,
            },
          ],
        })
      );
      await use({ seed: { mockAgents: [{ fixturePath, fixtureAgent: agentName }] } });
    },
  });

  test("E2E-001: ten tools refresh the row in place and a question changes the Needs you count", async ({
    page,
    runtime,
  }, info) => {
    const workspace = await resolveWorkspace(runtime);
    const host = await createLiveSession(runtime, workspace.id, "Background task");
    const target = await createLiveSession(runtime, workspace.id, "Review changes");
    const api = (id: string) => `/api/workspaces/${workspace.id}/sessions/${id}`;
    const prompt = (id: string, text: string) =>
      fetch(runtime.url(`${api(id)}/prompt`), {
        method: "POST",
        headers: { "content-type": "application/json" },
        body: JSON.stringify({
          message: text,
          message_id: randomUUID(),
          idempotency_key: randomUUID(),
        }),
      });
    const { frame } = await openBoardPage(page, runtime, host);
    await switchToKanban(frame);
    const background = await prompt(host, "Hold the other row");
    expect(background.ok).toBe(true);
    const working = column(frame, "working");
    await expect(working.getByTestId(`session-board-card-${host}`)).toBeVisible();
    const reads = { full: [] as string[], rows: 0 };
    const countRead = (request: Request) => {
      const url = new URL(request.url());
      if (request.method() !== "GET") return;
      if (/^\/api\/(?:workspaces\/[^/]+\/)?sessions\/?$/.test(url.pathname))
        reads.full.push(url.pathname + url.search);
      if (
        url.pathname === "/api/sessions/rows" &&
        url.searchParams.getAll("session_id").includes(target)
      )
        reads.rows++;
    };
    const response = await prompt(target, message);
    expect(response.ok).toBe(true);
    try {
      const status = working.getByTestId(`session-board-card-status-${target}`);
      const positions = () =>
        working
          .locator("[data-board-column][data-session-id]")
          .evaluateAll(cards => cards.map(card => card.getAttribute("data-session-id")));
      await expect(working.getByTestId(`session-board-card-${target}`)).toBeVisible();
      const before = await boardFacets(runtime, workspace.id, "exclude");
      await expectColumnCounts(frame, before);
      const order = await positions();
      expect(order).toEqual(expect.arrayContaining([host, target]));
      // A turn starts with a lifecycle refresh. Count every list request from the first tool to the last.
      page.on("request", countRead);
      await runtime.requestJSON(`${api(target)}/steer`, {
        method: "POST",
        body: JSON.stringify({
          text: "Start the inspection",
          message_id: randomUUID(),
          idempotency_key: randomUUID(),
        }),
      });
      await expect(status).toHaveText(/^Inspect file [1-9]$/);
      expect(await positions()).toEqual(order);
      await expect(status).toHaveText("Inspect file 10");
      expect(await positions()).toEqual(order);
      page.off("request", countRead);
      expect(reads.rows).toBeGreaterThan(0);
      expect(reads.full.length, JSON.stringify(reads.full)).toBeLessThanOrEqual(2);
      const needsYou = column(frame, "needs_you");
      await expect(needsYou.getByTestId(`session-board-card-status-${target}`)).toHaveText("Input");
      const after = await boardFacets(runtime, workspace.id, "exclude");
      expect(after.needs_you).toBe(before.needs_you + 1);
      await expectColumnCounts(frame, after);
      const hostCard = working.getByTestId(`session-board-card-${host}`);
      await expect(hostCard.getByTestId(`session-board-card-status-${host}`)).toHaveText(
        "Review notes"
      );
      // The notification covers the working row in the narrow viewport until it leaves.
      await expect(page.getByTestId("os-attention-toast-needs-you")).toBeHidden();
      await captureSessionRows(page, info, "board", hostCard);
      await frame
        .getByRole("group", { name: "View" })
        .getByRole("button", { name: "List" })
        .click();
      const row = page.getByTestId(`session-sidebar-session-${host}`);
      await expect(row).toHaveAccessibleName(/Review notes/);
      await expect(page.getByTestId(`session-sidebar-session-${target}`)).toHaveAttribute(
        "data-status",
        "waiting-for-input"
      );
      await captureSessionRows(page, info, "list", row);
    } finally {
      page.off("request", countRead);
      await Promise.all([response.body?.cancel(), background.body?.cancel()]);
    }
  });
});

test("E2E-005: operator switches to Kanban, opens a card in the drawer over the board, and keeps both across reloads", async ({
  page: appPage,
  browserArtifacts,
  runtime,
}) => {
  const workspace = await resolveWorkspace(runtime);
  const seeded = await seedSessionsBoard(runtime, {
    workspaceId: workspace.id,
    agentName,
    prefix: "sess-e2e005",
    done: 2,
    family: true,
  });
  const host = await createLiveSession(runtime, workspace.id, "Board host session");
  const target = await createLiveSession(runtime, workspace.id, "Board target session");
  const { frame, windowId } = await openBoardPage(appPage, runtime, host);
  const toggle = frame.getByRole("group", { name: "View" });
  const list = toggle.getByRole("button", { name: "List" });
  const kanban = toggle.getByRole("button", { name: "Kanban" });
  await expect(list).toHaveAttribute("aria-pressed", "true");
  await browserArtifacts.captureScreenshot("sessions-board-list-head", appPage);

  // Keyboard: focus the selected item, move with ArrowRight, select with Enter.
  await list.focus();
  await appPage.keyboard.press("ArrowRight");
  await expect(kanban).toBeFocused();
  await appPage.keyboard.press("Enter");
  await expect(frame.getByTestId("sessions-board")).toBeVisible();
  await expect(kanban).toHaveAttribute("aria-pressed", "true");
  await expect(toggle.locator('[aria-pressed="true"]')).toHaveCount(1);

  await expectColumnCounts(frame, await boardFacets(runtime, workspace.id, "exclude"));
  await (await openHideChildren(appPage, frame)).click();
  await appPage.keyboard.press("Escape");
  await expectColumnCounts(frame, await boardFacets(runtime, workspace.id));
  const failedChild = seeded.children![0]!;
  const childCard = column(frame, "needs_you").getByTestId(`session-board-card-${failedChild}`);
  await expect(childCard.getByTestId(`session-board-card-status-${failedChild}`)).toHaveText(
    "Failed"
  );
  await expect(childCard.getByTestId(`session-board-card-parent-${failedChild}`)).toHaveText(
    "Board coordinator"
  );
  await browserArtifacts.captureScreenshot("sessions-board-kanban", appPage);

  // The complete head must fit before Playwright can scroll a clipped control into view.
  const desktop = appPage.viewportSize()!;
  await appPage.setViewportSize({ width: 390, height: 844 });
  await expect(frame.getByTestId("session-view-controls-trigger")).toBeInViewport({ ratio: 1 });
  const create = frame.getByTestId("sessions-board-new-session");
  const closeWindow = frame.getByRole("button", { name: "Close window", exact: true });
  await expect(create).toHaveAccessibleName("New session");
  await expect(create).toBeInViewport({ ratio: 1 });
  await expect(closeWindow).toBeInViewport({ ratio: 1 });
  await create.click({ trial: true });
  await closeWindow.click({ trial: true });
  await appPage.setViewportSize(desktop);
  await expect(kanban).toHaveAttribute("aria-pressed", "true");

  // The view belongs to the window: a reload keeps the board.
  await appPage.reload({ waitUntil: "domcontentloaded" });
  await expect(frame.getByTestId("sessions-board")).toBeVisible();

  // A card opens its session in the drawer: the window keeps the board and shows that session.
  const card = frame.getByTestId(`session-board-card-${target}`);
  await card.click();
  const openedFrame = sessionWindow(appPage, target);
  const drawer = openedFrame.getByRole("dialog", { name: "Board target session" });
  await expect(drawer).toBeVisible();
  await expect(openedFrame.getByTestId("sessions-board")).toBeVisible();
  await expect(openedFrame.getByTestId(`session-board-card-${target}`)).toHaveAttribute(
    "aria-current",
    "true"
  );
  await expect(drawer.getByRole("button", { name: "Send message" })).toBeVisible();
  await expect(appPage).toHaveURL(/[?&]drawer=open/);
  await browserArtifacts.captureScreenshot("sessions-board-drawer", appPage);

  // Let the daemon change the layout, but hold the close reply until Back has restored the URL.
  const drawerUrl = new URL(appPage.url());
  const commands = `**/api/workspaces/${encodeURIComponent(workspace.id)}/window-manager/commands*`;
  let accepting = true;
  let close: Route | undefined;
  let reply: APIResponse | undefined;
  const holdClose = (route: Route) => {
    const request = route.request();
    if (!accepting || close || request.method() !== "POST") return route.fallback();
    const { command_id: commandId, payload } = request.postDataJSON() as {
      command_id: string;
      payload: { window_id?: string; route?: { pathname: string; search?: { drawer?: string } } };
    };
    if (
      commandId !== "window.navigate" ||
      payload.window_id !== windowId ||
      payload.route?.pathname !== drawerUrl.pathname ||
      payload.route.search?.drawer !== undefined
    ) {
      return route.fallback();
    }
    // The test owns this paused route until it delivers or aborts it in finally.
    close = route;
  };
  await appPage.route(commands, holdClose);
  try {
    await appPage.keyboard.press("Escape");
    await expect
      .poll(() => close !== undefined, {
        message: "Escape must send the target drawer close command",
      })
      .toBe(true);
    reply = await close!.fetch();
    expect(reply.ok()).toBe(true);
    expect(await reply.json()).toMatchObject({ applied: true });
    await expect(drawer).toHaveCount(0);
    await expect(openedFrame.getByTestId(`session-board-card-${target}`)).toBeFocused();
    await expect(appPage).toHaveURL(
      url => url.pathname === drawerUrl.pathname && !url.searchParams.has("drawer")
    );
    await appPage.goBack({ waitUntil: "commit" });
    await expect(appPage).toHaveURL(drawerUrl.href);
  } finally {
    accepting = false;
    // Removing the last handler while the route is paused forwards the POST again.
    // Finish delivery first so the queued reopen sees the applied revision.
    try {
      if (close) {
        if (reply) await close.fulfill({ response: reply });
        else await close.abort();
      }
    } finally {
      await appPage.unroute(commands, holdClose);
    }
  }
  // A close that expired in the browser would exercise a lost reply instead.
  const delivered = await close!.request().response();
  expect(await delivered?.json()).toMatchObject({ applied: true });
  await expect(drawer).toBeVisible();
  await expect(appPage).toHaveURL(drawerUrl.href);
  await appPage.reload({ waitUntil: "domcontentloaded" });
  await expect(drawer).toBeVisible();
  await expect(appPage).toHaveURL(drawerUrl.href);
  await expect(openedFrame.getByTestId("sessions-board")).toBeVisible();

  // Open full session: the same window shows that session in List, and keeps it on reload.
  await drawer.getByTestId("session-board-drawer-expand").click();
  await expect(openedFrame.getByTestId("sessions-board")).toHaveCount(0);
  const openedList = openedFrame
    .getByRole("group", { name: "View" })
    .getByRole("button", { name: "List" });
  await expect(openedList).toHaveAttribute("aria-pressed", "true");
  await expect(appPage).not.toHaveURL(/[?&]drawer=open/);

  await appPage.reload({ waitUntil: "domcontentloaded" });
  await expect(sessionWindow(appPage, target)).toBeVisible();
  await expect(openedList).toHaveAttribute("aria-pressed", "true");
});

test("Issue 2255: pressing a board card again before confirmation sends one command and adds one history entry", async ({
  page,
  runtime,
}) => {
  await page.setViewportSize({ width: 1600, height: 1000 });
  const workspace = await resolveWorkspace(runtime);
  const host = await createLiveSession(runtime, workspace.id, "Board host session");
  const target = await createLiveSession(runtime, workspace.id, "Board target session");
  const { frame, windowId } = await openBoardPage(page, runtime, host);
  await switchToKanban(frame);
  await expect(page).toHaveURL(
    url =>
      url.pathname.endsWith(`/sessions/${encodeURIComponent(host)}`) &&
      !url.searchParams.has("drawer")
  );
  const hostUrl = page.url();
  const targetPath = `/agents/${agentName}/sessions/${encodeURIComponent(target)}`;
  const targetFrame = sessionWindow(page, target);
  const cardId = `session-board-card-${target}`;
  const drawer = targetFrame.getByRole("dialog", { name: "Board target session" });
  const commands = `**/api/workspaces/${encodeURIComponent(workspace.id)}/window-manager/commands*`;
  let holding = true;
  let held: Route | undefined;
  let navigations = 0;
  const holdFirstOpen = (route: Route) => {
    const request = route.request();
    if (request.method() !== "POST") return route.fallback();
    const { command_id: commandId, payload } = request.postDataJSON() as {
      command_id: string;
      payload: { window_id?: string; route?: { pathname: string } };
    };
    if (
      commandId !== "window.navigate" ||
      payload.window_id !== windowId ||
      payload.route?.pathname !== targetPath
    ) {
      return route.fallback();
    }
    navigations++;
    if (!holding || navigations > 1) return route.fallback();
    // Pause before the daemon can publish either its layout event or its reply.
    held = route;
  };
  await page.route(commands, holdFirstOpen);
  try {
    await frame.getByTestId(cardId).click();
    await expect
      .poll(() => Boolean(held), { message: "Expected the card's in-place navigation" })
      .toBe(true);
    const first = held!;
    expect(first.request().postDataJSON()).toMatchObject({
      payload: { instance_key: target, route: { search: { drawer: "open" } } },
    });
    const projectedCard = targetFrame.getByTestId(cardId);
    await expect(projectedCard).toHaveAttribute("aria-current", "true");
    await projectedCard.click({ timeout: 5_000 });

    holding = false;
    const [reply] = await Promise.all([
      page.waitForResponse(response => response.request() === first.request(), { timeout: 8_000 }),
      first.continue(),
    ]);
    expect(reply.ok()).toBe(true);
    expect(await reply.json()).toMatchObject({ applied: true });
    await expect(page).toHaveURL(
      url => url.pathname === targetPath && url.searchParams.get("drawer") === "open"
    );
    await expect(drawer).toBeVisible();
    const drawerUrl = page.url();

    await page.goBack({ waitUntil: "commit" });
    await expect(page).toHaveURL(hostUrl);
    // Back can reopen the host in a different window. Its focus follows any queued repeat.
    await expect(frame).toHaveAttribute("data-focused", "");
    expect(navigations).toBe(1);
    await page.goForward({ waitUntil: "commit" });
    await expect(page).toHaveURL(drawerUrl);
    await expect(targetFrame).toHaveAttribute("data-focused", "");
    await expect(drawer).toBeVisible();
  } finally {
    const pending = holding ? held : undefined;
    holding = false;
    try {
      if (pending) await pending.abort();
    } finally {
      await page.unroute(commands, holdFirstOpen);
    }
  }
});

test("E2E-003: annotated members fold under their lead in List, and an unfolded branch survives a reload", async ({
  page: appPage,
  browserArtifacts,
  runtime,
}) => {
  const workspace = await resolveWorkspace(runtime);
  const seeded = await seedSessionsBoard(runtime, {
    workspaceId: workspace.id,
    agentName,
    prefix: "sess-e2e003",
    annotated: true,
  });
  const lead = seeded.lead!;
  const members = seeded.members!;
  const helper = seeded.helper!;
  const host = await createLiveSession(runtime, workspace.id, "Swarm host session");
  const { frame } = await openBoardPage(appPage, runtime, host);
  const sidebar = frame.getByTestId("session-sidebar");
  const thread = sidebar.getByTestId(`session-sidebar-thread-${lead}`);
  const row = (id: string) => sidebar.getByTestId(`session-sidebar-session-${id}`);
  const summary = thread.getByRole("button", { name: "Toggle 4 members" });

  // Folded by default: the lead row carries the group summary and no member row shows.
  await expect(row(lead)).toBeVisible();
  await expect(summary).toHaveAttribute("aria-expanded", "false");
  await expect(summary).toContainText("4 members");
  for (const id of [...members, helper]) await expect(row(id)).toHaveCount(0);
  await browserArtifacts.captureScreenshot("session-list-annotated-folded", appPage);

  // Unfold: three member rows nest under the lead; the helper folds under its member.
  await summary.click();
  await expect(summary).toHaveAttribute("aria-expanded", "true");
  const leadBranch = sidebar.locator(`[id="session-sidebar-branch-${lead}"]`);
  for (const id of members)
    await expect(leadBranch.getByTestId(`session-sidebar-session-${id}`)).toBeVisible();
  await expect(row(helper)).toHaveCount(0);
  const memberToggle = sidebar.getByTestId(`session-sidebar-thread-toggle-${members[0]}`);
  await expect(memberToggle).toHaveAttribute("aria-expanded", "false");
  await expect(memberToggle).toHaveText("+1");
  await expect(memberToggle).toHaveAccessibleName("Toggle 1 nested session under Member schema");
  await memberToggle.click();
  const memberBranch = sidebar.locator(`[id="session-sidebar-branch-${members[0]}"]`);
  await expect(memberBranch.getByTestId(`session-sidebar-session-${helper}`)).toBeVisible();
  await browserArtifacts.captureScreenshot("session-list-annotated-unfolded", appPage);

  // The operator's choice persists for that lead and that member.
  await appPage.reload({ waitUntil: "domcontentloaded" });
  await expect(summary).toHaveAttribute("aria-expanded", "true");
  for (const id of members) await expect(row(id)).toBeVisible();
  await expect(memberBranch.getByTestId(`session-sidebar-session-${helper}`)).toBeVisible();
});

test("E2E-006: Done pages 50 cards with Load more and archived sessions stay in the Archive bar", async ({
  page: appPage,
  browserArtifacts,
  runtime,
}) => {
  const workspace = await resolveWorkspace(runtime);
  const seeded = await seedSessionsBoard(runtime, {
    workspaceId: workspace.id,
    agentName,
    prefix: "sess-e2e006",
    done: 60,
    archived: 3,
  });
  const host = await createLiveSession(runtime, workspace.id, "Board host session");
  const { frame } = await openBoardPage(appPage, runtime, host);
  await switchToKanban(frame);
  console.log(`E2E-006_BASE_URL=${new URL(appPage.url()).origin}`);

  const done = column(frame, "done");
  // The runtime fixture owns a few sessions of its own; counts come from the daemon.
  const doneCount = (await boardFacets(runtime, workspace.id)).done;
  expect(doneCount).toBeGreaterThanOrEqual(60);
  await expect(frame.getByRole("region", { name: `Done, ${doneCount} sessions` })).toBeVisible();
  await expect(done.locator('[data-testid^="session-board-card-"][data-board-column]')).toHaveCount(
    50
  );
  const more = frame.getByTestId("sessions-board-load-more-done");
  await expect(more).toContainText(`50 of ${doneCount}`);
  await more.click();
  await expect(done.locator('[data-testid^="session-board-card-"][data-board-column]')).toHaveCount(
    Math.min(doneCount, 100)
  );
  await expect(more).toHaveCount(0);

  const archive = frame.getByTestId("sessions-board-archive-toggle");
  await expect(archive).toHaveText(/Archive\s*3/);
  await expect(archive).toHaveAttribute("aria-expanded", "false");
  await archive.click();
  const body = frame.getByTestId("sessions-board-archive-body");
  for (const id of seeded.archived) {
    await expect(body.getByTestId(`session-board-card-${id}`)).toBeVisible();
    await expect(done.getByTestId(`session-board-card-${id}`)).toHaveCount(0);
  }
  // The shelf scrolls sideways, so it clips on every axis: a card's 2 px focus ring must fit inside.
  const clipBox = (await body.boundingBox())!;
  const cardBox = (await body
    .getByTestId(`session-board-card-${seeded.archived[0]}`)
    .boundingBox())!;
  expect(cardBox.y - clipBox.y).toBeGreaterThanOrEqual(2);
  expect(cardBox.x - clipBox.x).toBeGreaterThanOrEqual(2);
  expect(clipBox.y + clipBox.height - (cardBox.y + cardBox.height)).toBeGreaterThanOrEqual(2);
  await browserArtifacts.captureScreenshot("sessions-board-archive", appPage);
});

test.describe("Sessions board renderer profile", () => {
  const report = process.env.COMPOZY_BOARD_PROFILE_OUTPUT;
  test.skip(!report, "The paired renderer job supplies the output path");
  test.use({
    runtimeOptions: {
      modelsDevEnabled: false,
      seed: {
        mockAgents: [{ fixturePath, fixtureAgent: agentName }],
        marketplaceCatalog: { extensions: [] },
      },
    },
  });

  test("profile a board with 100 cards during catalog updates", async ({ page, runtime }) => {
    const workspace = await resolveWorkspace(runtime);
    await seedSessionsBoard(runtime, { workspaceId: workspace.id, agentName, done: 100 });
    const host = await createLiveSession(runtime, workspace.id, "Board profile host");
    const { frame } = await openBoardPage(page, runtime, host);
    const cdp = await page.context().newCDPSession(page);
    await cdp.send("Performance.enable");
    const sample = async () => {
      await page.evaluate(
        () =>
          new Promise<void>(resolve =>
            requestAnimationFrame(() => requestAnimationFrame(() => resolve()))
          )
      );
      const { metrics } = await cdp.send("Performance.getMetrics");
      return Object.fromEntries(metrics.map(metric => [metric.name, metric.value]));
    };
    const initial = await sample();
    await switchToKanban(frame);
    const cards = column(frame, "done").locator(
      '[data-testid^="session-board-card-"][data-board-column]'
    );
    await expect(cards).toHaveCount(50);
    const firstPage = await sample();
    await frame.getByTestId("sessions-board-load-more-done").click();
    await expect(cards).toHaveCount(100);
    const secondPage = await sample();
    await expect(frame.getByTestId(`session-board-card-${host}`)).toBeAttached();
    const catalogReads: Record<string, number> = {};
    const countRead = (request: Request) => {
      const url = new URL(request.url());
      if (request.method() !== "GET") return;
      let key: string;
      if (url.pathname === "/api/sessions") key = url.searchParams.get("board_column") ?? "list";
      else if (url.pathname === "/api/sessions/facets") key = "facets";
      else return;
      catalogReads[key] = (catalogReads[key] ?? 0) + 1;
    };
    page.on("request", countRead);
    const updateMs: number[] = [];
    const renameCards = async () => {
      for (let index = 0; index < 6; index++) {
        const name = `Board profile revision ${index}`;
        const start = performance.now();
        await runtime.requestJSON(`/api/workspaces/${workspace.id}/sessions/${host}`, {
          method: "PATCH",
          body: JSON.stringify({ name }),
        });
        await page.waitForFunction(
          ({ host, name }) =>
            document
              .querySelector(`[data-testid="session-board-card-${CSS.escape(host)}"]`)
              ?.textContent?.includes(name),
          { host, name }
        );
        updateMs.push(performance.now() - start);
      }
      await expect(cards).toHaveCount(100);
      return await sample();
    };
    // Capture daemon CPU and browser activity over the same 35-second workload.
    const [profile, renames] = await Promise.allSettled([
      runBrowserRuntimeCLIJSON(
        runtime,
        [
          "daemon",
          "profile",
          "cpu",
          "--seconds",
          "35",
          "--file",
          report!.replace(/\.json$/u, ".pprof"),
        ],
        { timeoutMs: 50_000 }
      ),
      renameCards(),
    ]);
    if (profile.status === "rejected") throw profile.reason;
    if (renames.status === "rejected") throw renames.reason;
    const updated = renames.value;
    const windowEnd = await sample();
    page.off("request", countRead);
    expect(Object.values(catalogReads).reduce((sum, count) => sum + count, 0)).toBeGreaterThan(0);
    await writeFile(
      report!,
      JSON.stringify({ initial, firstPage, secondPage, updated, updateMs, windowEnd, catalogReads })
    );
    await cdp.detach();
    await page.screenshot({ path: report!.replace(/\.json$/u, ".png") });
  });
});

test("E2E-007: child sessions start hidden under a highlighted rollup, and showing them adds cards and counts that survive a reload", async ({
  page: appPage,
  browserArtifacts,
  runtime,
}) => {
  const workspace = await resolveWorkspace(runtime);
  const seeded = await seedSessionsBoard(runtime, {
    workspaceId: workspace.id,
    agentName,
    prefix: "sess-e2e007",
    family: true,
  });
  const parent = seeded.parent!;
  const children = seeded.children!;
  const host = await createLiveSession(runtime, workspace.id, "Board host session");
  const { frame } = await openBoardPage(appPage, runtime, host);
  await switchToKanban(frame);
  console.log(`E2E-006_BASE_URL=${new URL(appPage.url()).origin}`);

  const hide = await openHideChildren(appPage, frame);
  await expect(hide).toHaveAttribute("aria-checked", "true");
  await appPage.keyboard.press("Escape");
  for (const id of children) {
    await expect(frame.getByTestId(`session-board-card-${id}`)).toHaveCount(0);
  }
  const rollup = frame.getByTestId(`session-board-card-children-${parent}`);
  await expect(rollup).toHaveText("3");
  await expect(rollup).toHaveAttribute("data-needs-you", "true");
  await expectColumnCounts(frame, await boardFacets(runtime, workspace.id, "exclude"));
  await browserArtifacts.captureScreenshot("sessions-board-children-hidden", appPage);

  await openHideChildren(appPage, frame);
  await hide.click();
  await expect(hide).toHaveAttribute("aria-checked", "false");
  await appPage.keyboard.press("Escape");
  await expect(
    column(frame, "needs_you").getByTestId(`session-board-card-parent-${children[0]}`)
  ).toHaveText("Board coordinator");
  await expectColumnCounts(frame, await boardFacets(runtime, workspace.id));

  await appPage.reload({ waitUntil: "domcontentloaded" });
  await openHideChildren(appPage, frame);
  await expect(hide).toHaveAttribute("aria-checked", "false");
});

test("E2E-008: operator multi-selects board cards and stops and archives them in one batch", async ({
  page: appPage,
  browserArtifacts,
  runtime,
}) => {
  const workspace = await resolveWorkspace(runtime);
  const host = await createLiveSession(runtime, workspace.id, "Board host session");
  const first = await createLiveSession(runtime, workspace.id, "Board bulk first");
  const second = await createLiveSession(runtime, workspace.id, "Board bulk second");
  const { frame } = await openBoardPage(appPage, runtime, host);
  await switchToKanban(frame);
  console.log(`E2E-006_BASE_URL=${new URL(appPage.url()).origin}`);

  const firstCard = frame.getByTestId(`session-board-card-${first}`);
  const secondCard = frame.getByTestId(`session-board-card-${second}`);
  await firstCard.click({ modifiers: ["ControlOrMeta"] });
  // An open selection turns a plain click into a toggle; nothing opens.
  await secondCard.click();
  await expect(frame.getByTestId("sessions-board-selection-count")).toHaveText("2 selected");
  await expect(firstCard).toHaveAttribute("aria-pressed", "true");
  await expect(frame.getByTestId("sessions-board-new-session")).toHaveCount(0);

  await secondCard.click({ button: "right" });
  const menu = appPage.getByTestId("sessions-board-selection-menu");
  await expect(menu.getByTestId("sessions-board-selection-menu-count")).toHaveText("2 sessions");
  await browserArtifacts.captureScreenshot("sessions-board-selection-menu", appPage);
  await menu.getByTestId("sessions-board-selection-menu-archive").click();

  // Both cards leave the columns for the Archive bar, and the selection empties with them.
  await expect(firstCard).toHaveCount(0);
  await expect(secondCard).toHaveCount(0);
  await expect(frame.getByTestId("sessions-board-archive-toggle")).toHaveText(/Archive\s*2/);
  await expect(frame.getByTestId("sessions-board-selection-bar")).toHaveCount(0);
  await expect(frame.getByTestId("sessions-board-new-session")).toBeVisible();
});

test("E2E-006: Kanban label columns render dynamic buckets, preserve grandchild tree across drag & keyboard clear, check counts/filter focus/paging/error recovery, and restore Status folds", async ({
  page: appPage,
  browserArtifacts,
  runtime,
}) => {
  await appPage.setViewportSize({ width: 1440, height: 900 });
  const workspace = await resolveWorkspace(runtime);

  // Seed Priority (Single: Urgent, High, Normal), Flags (Multiple: Reference, Dogfood, Focus), and standalone Release.
  const cat0 = await runtime.requestJSON<{ revision: string }>(
    "/api/session-labels?profile=default"
  );
  const grp = await runtime.requestJSON<{ revision: string; group: { id: string } }>(
    "/api/session-labels/edits?profile=default",
    {
      method: "POST",
      body: JSON.stringify({
        op: "create_group",
        expected_revision: cat0.revision,
        name: "Priority",
        mode: "single",
      }),
    }
  );
  const flagsGrp = await runtime.requestJSON<{ revision: string; group: { id: string } }>(
    "/api/session-labels/edits?profile=default",
    {
      method: "POST",
      body: JSON.stringify({
        op: "create_group",
        expected_revision: grp.revision,
        name: "Flags",
        mode: "multiple",
      }),
    }
  );
  let rev = flagsGrp.revision;
  const ids: Record<string, string> = {};
  for (const [name, color, group_id] of [
    ["Urgent", "#EF4444", grp.group.id],
    ["High", "#F97316", grp.group.id],
    ["Normal", "#3B82F6", grp.group.id],
    ["Reference", "#8B5CF6", flagsGrp.group.id],
    ["Dogfood", "#3B82F6", flagsGrp.group.id],
    ["Focus", "#EF4444", flagsGrp.group.id],
    ["Release", "#10B981", null],
  ] as const) {
    const res = await runtime.requestJSON<{ revision: string; label: { id: string } }>(
      "/api/session-labels/edits?profile=default",
      {
        method: "POST",
        body: JSON.stringify({ op: "create_label", expected_revision: rev, name, color, group_id }),
      }
    );
    rev = res.revision;
    ids[name] = res.label.id;
  }

  const host = await createLiveSession(runtime, workspace.id, "Board labels host");
  const extra1 = await createLiveSession(runtime, workspace.id, "Unlabeled backlog 1");
  const extra2 = await createLiveSession(runtime, workspace.id, "Unlabeled backlog 2");
  const parent = await createLiveSession(runtime, workspace.id, "Fix checkout");
  const childRes = await runtime.requestJSON<{ session: { id: string } }>(
    "/api/sessions?profile=default",
    {
      method: "POST",
      body: JSON.stringify({
        agent_name: agentName,
        workspace: workspace.id,
        name: "Check webhook retries",
        parent_session_id: parent,
      }),
    }
  );
  const child = childRes.session.id;
  const grandchildRes = await runtime.requestJSON<{ session: { id: string } }>(
    "/api/sessions?profile=default",
    {
      method: "POST",
      body: JSON.stringify({
        agent_name: agentName,
        workspace: workspace.id,
        name: "Inspect retry backoff",
        parent_session_id: child,
      }),
    }
  );
  const grandchild = grandchildRes.session.id;

  const initialChildDetail = await runtime.requestJSON<{
    session: { state: string; board_column: string };
  }>(`/api/workspaces/${workspace.id}/sessions/${child}?profile=default`);
  const initialGrandchildDetail = await runtime.requestJSON<{
    session: { state: string; board_column: string };
  }>(`/api/workspaces/${workspace.id}/sessions/${grandchild}?profile=default`);
  const initialParentDetail = await runtime.requestJSON<{
    session: { state: string; board_column: string };
  }>(`/api/workspaces/${workspace.id}/sessions/${parent}?profile=default`);

  // Assign Urgent + Release to parent.
  const cur = await runtime.requestJSON<{ revision: string }>(
    `/api/workspaces/${workspace.id}/sessions/${parent}/labels?profile=default`
  );
  await runtime.requestJSON(
    `/api/workspaces/${workspace.id}/sessions/${parent}/labels?profile=default`,
    {
      method: "PATCH",
      body: JSON.stringify({
        expected_revision: cur.revision,
        catalog_revision: rev,
        add: [ids.Urgent, ids.Release],
      }),
    }
  );

  const { frame } = await openBoardPage(appPage, runtime, host);
  await switchToKanban(frame);
  console.log(`E2E-006_BASE_URL=${new URL(appPage.url()).origin}`);

  // Start in Status mode with separate child cards visible AND a folded Status column (Done)
  // so return to Status proves both settings survive label-column mode.
  const hideChildren = await openHideChildren(appPage, frame);
  await hideChildren.click();
  await expect(hideChildren).toHaveAttribute("aria-checked", "false");
  await appPage.keyboard.press("Escape");
  await expect(frame.getByTestId(`session-board-card-${child}`)).toBeVisible();
  await expect(frame.getByTestId(`session-board-card-${grandchild}`)).toBeVisible();

  await frame.getByTestId("sessions-board-column-toggle-done").click();
  await expect(column(frame, "done")).toHaveAttribute("data-collapsed", "true");

  // Cap real daemon page size for No Priority to 2 so per-column Load more continuation runs
  // against real server cursors and totals, and fail the populated Urgent column once with 503
  // to verify per-column Retry recovery while sibling columns remain healthy.
  let failUrgentColumnOnce = true;
  const boardRoutes = async (route: Route) => {
    const url = new URL(route.request().url());
    if (url.pathname !== "/api/sessions" || route.request().method() !== "GET") {
      return route.fallback();
    }
    const bucket = url.searchParams.get("label_bucket");
    if (bucket === ids.Urgent && failUrgentColumnOnce) {
      failUrgentColumnOnce = false;
      return route.fulfill({
        status: 503,
        contentType: "application/json",
        body: JSON.stringify({ code: "unavailable", message: "Urgent column temporarily failed" }),
      });
    }
    if (bucket === "none") {
      url.searchParams.set("limit", "2");
      return route.continue({ url: url.toString() });
    }
    return route.fallback();
  };
  await appPage.route("**/api/sessions**", boardRoutes);

  try {
    // Switch Columns → Priority in View options.
    await frame.getByTestId("sessions-board-view-options-trigger").click();
    await appPage.getByTestId("sessions-board-columns-label-priority").click();
    await appPage.keyboard.press("Escape");

    // Verify dynamic columns, exact counts, and ONE unified root card (no separate child/grandchild cards).
    const urgentCol = frame.getByTestId(`board-label-column-${ids.Urgent}`);
    const highCol = frame.getByTestId(`board-label-column-${ids.High}`);
    const normalCol = frame.getByTestId(`board-label-column-${ids.Normal}`);
    const noneCol = frame.getByTestId("board-label-column-none");
    await expect(urgentCol).toBeVisible();
    await expect(highCol).toBeVisible();
    await expect(normalCol).toBeVisible();
    await expect(noneCol).toBeVisible();
    await expect(frame.getByTestId(`board-label-column-count-${ids.High}`)).toHaveText("0");
    await expect(frame.getByTestId(`board-label-column-count-${ids.Normal}`)).toHaveText("0");
    await expect(frame.getByTestId("board-label-column-count-none")).toHaveText("3");

    // Per-column read error recovery: Urgent column shows inline error + Retry while others work.
    await expect(urgentCol.getByText("Couldn’t load Urgent.")).toBeVisible();
    await urgentCol.getByRole("button", { name: "Retry" }).click();
    await expect(urgentCol.getByText("Couldn’t load Urgent.")).toHaveCount(0);
    await expect(frame.getByTestId(`board-label-column-count-${ids.Urgent}`)).toHaveText("1");
    await expect(urgentCol.getByTestId(`board-label-card-${parent}`)).toBeVisible();
    await expect(frame.getByTestId(`board-label-card-${child}`)).toHaveCount(0);
    await expect(frame.getByTestId(`board-label-card-${grandchild}`)).toHaveCount(0);

    // Per-column continuation: No Priority initially loads 2 of 3 roots; Load more fetches the 3rd.
    await expect(noneCol.locator('[data-testid^="board-label-card-sess-"]')).toHaveCount(2);
    const loadMoreBtn = noneCol.getByRole("button", { name: "Load more" });
    await expect(loadMoreBtn).toBeVisible();
    const nextCursorReq = appPage.waitForResponse(response => {
      const url = new URL(response.url());
      return (
        url.pathname === "/api/sessions" &&
        url.searchParams.get("label_bucket") === "none" &&
        Boolean(url.searchParams.get("cursor")) &&
        response.ok()
      );
    });
    await loadMoreBtn.click();
    await nextCursorReq;
    await expect(noneCol.locator('[data-testid^="board-label-card-sess-"]')).toHaveCount(3);
    await expect(noneCol.getByTestId(`board-label-card-${host}`)).toBeVisible();
    await expect(noneCol.getByTestId(`board-label-card-${extra1}`)).toBeVisible();
    await expect(noneCol.getByTestId(`board-label-card-${extra2}`)).toBeVisible();
    await expect(loadMoreBtn).toHaveCount(0);

    // Expand linked child tree via REAL keyboard Enter without opening root; verify child + grandchild.
    const childToggle = frame.getByTestId(`board-label-card-children-toggle-${parent}`);
    await childToggle.focus();
    await expect(childToggle).toBeFocused();
    await appPage.keyboard.press("Enter");
    await expect(childToggle).toHaveAttribute("aria-expanded", "true");
    await expect(urgentCol.getByTestId(`board-label-child-${child}`)).toBeVisible();
    await expect(urgentCol.getByTestId(`board-label-child-${grandchild}`)).toBeVisible();
    await expect(frame.getByRole("dialog")).toHaveCount(0);

    // Open the grandchild from the expanded disclosure and return with Escape.
    await urgentCol.getByTestId(`board-label-child-${grandchild}`).click();
    const grandchildFrame = sessionWindow(appPage, grandchild);
    const grandchildDrawer = grandchildFrame.getByRole("dialog", { name: "Inspect retry backoff" });
    await expect(grandchildDrawer).toBeVisible({ timeout: 20_000 });
    await appPage.keyboard.press("Escape");
    await expect(grandchildDrawer).toHaveCount(0);
    await expect(grandchildFrame.getByTestId(`board-label-column-${ids.Urgent}`)).toBeVisible();

    const activeBoardFrame = grandchildFrame;
    const activeUrgentCol = activeBoardFrame.getByTestId(`board-label-column-${ids.Urgent}`);
    const activeHighCol = activeBoardFrame.getByTestId(`board-label-column-${ids.High}`);
    const activeNormalCol = activeBoardFrame.getByTestId(`board-label-column-${ids.Normal}`);
    const activeNoneCol = activeBoardFrame.getByTestId("board-label-column-none");

    // Capture Kanban label columns visual parity (dark & light) with unified card surface.
    await browserArtifacts.captureScreenshot("session-labels-kanban-desktop-dark", appPage);
    await appPage.evaluate(() => {
      document.documentElement.classList.remove("dark");
      document.documentElement.dataset.theme = "light";
    });
    await browserArtifacts.captureScreenshot("session-labels-kanban-desktop-light", appPage);
    await appPage.evaluate(() => {
      document.documentElement.classList.add("dark");
      document.documentElement.dataset.theme = "dark";
    });

    // Collapse child tree with keyboard Space before dragging root.
    const activeChildToggle = activeUrgentCol.getByTestId(
      `board-label-card-children-toggle-${parent}`
    );
    await activeChildToggle.focus();
    await appPage.keyboard.press("Space");
    await expect(activeChildToggle).toHaveAttribute("aria-expanded", "false");

    // REAL drag of root card to empty Normal column; verify counts, tree, and unchanged child states.
    const rootCard = activeUrgentCol.getByTestId(`board-label-card-${parent}`);
    await rootCard.dragTo(activeNormalCol);
    await expect(activeNormalCol.getByTestId(`board-label-card-${parent}`)).toBeVisible();
    await expect(activeBoardFrame.getByTestId(`board-label-column-count-${ids.Urgent}`)).toHaveText(
      "0"
    );
    await expect(activeBoardFrame.getByTestId(`board-label-column-count-${ids.Normal}`)).toHaveText(
      "1"
    );
    await expect(activeNormalCol.getByTestId(`board-label-card-move-${parent}`)).toBeFocused();
    const normalChildrenToggle = activeNormalCol.getByTestId(
      `board-label-card-children-toggle-${parent}`
    );
    await normalChildrenToggle.focus();
    await expect(normalChildrenToggle).toBeFocused();
    await appPage.keyboard.press("Enter");
    await expect(activeNormalCol.getByTestId(`board-label-child-${child}`)).toBeVisible();
    await expect(activeNormalCol.getByTestId(`board-label-child-${grandchild}`)).toBeVisible();
    const afterDragChild = await runtime.requestJSON<{
      session: { state: string; board_column: string };
    }>(`/api/workspaces/${workspace.id}/sessions/${child}?profile=default`);
    const afterDragGrandchild = await runtime.requestJSON<{
      session: { state: string; board_column: string };
    }>(`/api/workspaces/${workspace.id}/sessions/${grandchild}?profile=default`);
    expect(afterDragChild.session).toMatchObject(initialChildDetail.session);
    expect(afterDragGrandchild.session).toMatchObject(initialGrandchildDetail.session);

    // Move error recovery: rewrite one PATCH to carry a stale expected_revision ("r0") so the REAL
    // daemon returns 409 session_label_stale; verify card stays in Normal, error notice shows,
    // focus returns to Move button, then retry succeeds cleanly.
    let failPatchOnce = true;
    const patchPattern = `**/api/workspaces/${encodeURIComponent(workspace.id)}/sessions/${encodeURIComponent(parent)}/labels**`;
    const failOncePatch = async (route: Route) => {
      if (route.request().method() === "PATCH" && failPatchOnce) {
        failPatchOnce = false;
        const body = JSON.parse(route.request().postData() ?? "{}") as Record<string, unknown>;
        return route.continue({
          postData: JSON.stringify({ ...body, expected_revision: "r0" }),
        });
      }
      return route.fallback();
    };
    await appPage.route(patchPattern, failOncePatch);
    try {
      const moveBtnForError = activeNormalCol.getByTestId(`board-label-card-move-${parent}`);
      await moveBtnForError.click();
      await appPage.getByTestId(`board-label-card-move-${parent}-to-none`).click();
      await expect(activeBoardFrame.getByTestId("board-label-notice")).toBeVisible();
      await expect(activeNormalCol.getByTestId(`board-label-card-${parent}`)).toBeVisible();
      await expect(moveBtnForError).toBeFocused();
    } finally {
      await appPage.unroute(patchPattern, failOncePatch);
    }

    // REAL keyboard Move to column (focus -> Enter -> ArrowDown -> Enter) to clear to No Priority.
    const moveBtn = activeNormalCol.getByTestId(`board-label-card-move-${parent}`);
    await moveBtn.focus();
    await expect(moveBtn).toBeFocused();
    await appPage.keyboard.press("Enter");
    const clearOption = appPage.getByTestId(`board-label-card-move-${parent}-to-none`);
    await expect(clearOption).toBeVisible();
    for (let step = 0; step < 5; step += 1) {
      const focused = await clearOption.evaluate(el => el === document.activeElement);
      if (focused) break;
      await appPage.keyboard.press("ArrowDown");
    }
    await appPage.keyboard.press("Enter");
    await expect(activeNoneCol.getByTestId(`board-label-card-${parent}`)).toBeVisible();
    // Spec _uiux.md §F: on a visible destination move, focus follows the moved card.
    await expect(
      activeNoneCol.getByTestId(`board-label-card-${parent}`).locator(":focus")
    ).toHaveCount(1);
    await expect(activeBoardFrame.getByTestId(`board-label-column-count-${ids.Normal}`)).toHaveText(
      "0"
    );
    await expect(activeBoardFrame.getByTestId("board-label-column-count-none")).toHaveText("4");

    // Release and live runtime state stayed intact on parent after clearing Priority.
    const afterClear = await runtime.requestJSON<{ label_ids: string[] }>(
      `/api/workspaces/${workspace.id}/sessions/${parent}/labels?profile=default`
    );
    expect(afterClear.label_ids).toEqual([ids.Release]);
    const afterClearParent = await runtime.requestJSON<{
      session: { state: string; board_column: string };
    }>(`/api/workspaces/${workspace.id}/sessions/${parent}?profile=default`);
    expect(afterClearParent.session).toMatchObject(initialParentDetail.session);

    // Drop under an active filter: move parent back to Urgent, filter Priority is Urgent,
    // then drag parent to High so it disappears from the filtered board and check focus recovery.
    await activeNoneCol.getByTestId(`board-label-card-${parent}`).dragTo(activeUrgentCol);
    await expect(activeUrgentCol.getByTestId(`board-label-card-${parent}`)).toBeVisible();
    await activeBoardFrame.getByTestId("sessions-board-filter-trigger").click();
    await appPage.getByRole("option", { name: "Labels", exact: true }).click();
    await appPage
      .getByTestId("session-label-filter-panel")
      .getByRole("checkbox", { name: /^Urgent\b/ })
      .click();
    await appPage.keyboard.press("Escape");
    await appPage.keyboard.press("Escape");
    await expect(activeBoardFrame.getByTestId("sessions-board-filter-chips")).toContainText(
      "Urgent"
    );
    await expect(activeBoardFrame.getByTestId("board-label-column-count-none")).toHaveText("0");

    // Move parent from Urgent to High under the Urgent filter: root disappears from the board.
    await activeUrgentCol.getByTestId(`board-label-card-${parent}`).dragTo(activeHighCol);
    await expect(activeBoardFrame.getByTestId(`board-label-card-${parent}`)).toHaveCount(0);
    await expect(activeBoardFrame.getByTestId(`board-label-column-count-${ids.Urgent}`)).toHaveText(
      "0"
    );
    await expect(activeBoardFrame.getByTestId(`board-label-column-count-${ids.High}`)).toHaveText(
      "0"
    );
    // Spec _uiux.md §F / _tests.md E2E-006: when a filter hides the moved root, focus returns
    // to the source column heading instead of dropping to document.body.
    await expect(
      activeUrgentCol.getByTestId(`board-label-column-heading-${ids.Urgent}`)
    ).toBeFocused();

    // Clear board filter and return to Status -> verify saved Status fold (Done) and separate
    // child cards (Hide children = false) are restored.
    await activeBoardFrame.getByTestId("sessions-board-filter-clear").click();
    await expect(activeHighCol.getByTestId(`board-label-card-${parent}`)).toBeVisible();

    await activeBoardFrame.getByTestId("sessions-board-view-options-trigger").click();
    await appPage.getByTestId("sessions-board-columns-status").click();
    await appPage.keyboard.press("Escape");
    await expect(activeBoardFrame.getByTestId("sessions-board-column-working")).toBeVisible();
    const doneColumn = column(activeBoardFrame, "done");
    await expect(doneColumn).toHaveAttribute("data-collapsed", "true");
    await expect(doneColumn.getByTestId(/^session-board-card-/u)).toHaveCount(0);
    await doneColumn.getByRole("button", { name: /Expand Done/i }).click();
    await expect(doneColumn).not.toHaveAttribute("data-collapsed", "true");
    await expect(doneColumn.getByTestId(`session-board-card-${child}`)).toBeVisible();
    await expect(doneColumn.getByTestId(`session-board-card-${grandchild}`)).toBeVisible();

    // Keyboard activation preserves the child visibility setting.
    await activeBoardFrame.getByTestId("sessions-board-view-options-trigger").click();
    const priorityGroupBy = appPage.getByTestId("sessions-board-group-by-label-priority");
    await expect(priorityGroupBy).toBeVisible();
    await expect(appPage.getByTestId("sessions-board-group-by-label-flags")).toBeVisible();
    await expect(appPage.getByTestId("sessions-board-columns-label-flags")).toBeVisible();
    await priorityGroupBy.focus();
    await expect(priorityGroupBy).toBeFocused();
    await appPage.keyboard.press("Enter");
    await expect(priorityGroupBy).toHaveAttribute("aria-checked", "true");
    await appPage.keyboard.press("Escape");

    const labelLanes = activeBoardFrame.getByTestId("sessions-board-label-lanes");
    const highLane = labelLanes.getByTestId(`sessions-board-label-lane-${ids.High}`);
    const noneLane = labelLanes.getByTestId("sessions-board-label-lane-none");
    await expect(highLane).toBeVisible();
    await expect(noneLane).toBeVisible();
    await expect(labelLanes.getByTestId(`sessions-board-label-lane-${ids.Urgent}`)).toHaveCount(0);
    // Spec _uiux.md §F: Status label lane header shows the exact root count (1), while open
    // Status columns render every matching session card when Hide children is off.
    await expect(highLane.getByTestId(`sessions-board-label-lane-${ids.High}-count`)).toHaveText(
      "1"
    );
    await expect(noneLane.getByTestId("sessions-board-label-lane-none-count")).toHaveText("3");
    await expect(highLane.getByTestId(`session-board-card-${parent}`)).toBeVisible();
    await expect(highLane.getByTestId(`session-board-card-${child}`)).toBeVisible();
    await expect(highLane.getByTestId(`session-board-card-${grandchild}`)).toBeVisible();
    await expect(activeBoardFrame.getByTestId("sessions-board-collapse-all")).toBeVisible();

    // Fold and reopen a Status label swimlane: the root count stays 1 in both states.
    await highLane.getByTestId(`sessions-board-label-lane-${ids.High}-header`).click();
    await expect(highLane).toHaveAttribute("data-collapsed", "true");
    await expect(highLane.getByTestId(`sessions-board-label-lane-${ids.High}-count`)).toHaveText(
      "1"
    );
    await highLane.getByTestId(`sessions-board-label-lane-${ids.High}-header`).click();
    await expect(highLane).not.toHaveAttribute("data-collapsed", "true");
    await expect(highLane.getByTestId(`sessions-board-label-lane-${ids.High}-count`)).toHaveText(
      "1"
    );

    // Toggle Hide child sessions ON inside Status label swimlanes -> child/grandchild cards hide
    // while High keeps exact root count 1 and No Priority remains 3.
    const hideChildrenInLanes = await openHideChildren(appPage, activeBoardFrame);
    await hideChildrenInLanes.click();
    await expect(hideChildrenInLanes).toHaveAttribute("aria-checked", "true");
    await appPage.keyboard.press("Escape");
    await expect(highLane.getByTestId(`sessions-board-label-lane-${ids.High}-count`)).toHaveText(
      "1"
    );
    await expect(noneLane.getByTestId("sessions-board-label-lane-none-count")).toHaveText("3");
    await expect(highLane.getByTestId(`session-board-card-${parent}`)).toBeVisible();
    await expect(highLane.getByTestId(`session-board-card-${child}`)).toHaveCount(0);
    await expect(highLane.getByTestId(`session-board-card-${grandchild}`)).toHaveCount(0);

    // Switching Columns -> Priority -> Status suspends Group by & Hide children in label-column
    // mode and restores BOTH Status label swimlanes and Hide children = true on return.
    await activeBoardFrame.getByTestId("sessions-board-view-options-trigger").click();
    await appPage.getByTestId("sessions-board-columns-label-priority").click();
    await expect(appPage.getByTestId("sessions-board-group-by-label-priority")).toHaveCount(0);
    await expect(appPage.getByTestId("sessions-board-hide-children")).toHaveCount(0);
    await appPage.keyboard.press("Escape");
    await expect(activeBoardFrame.getByTestId(`board-label-column-${ids.High}`)).toBeVisible();

    await activeBoardFrame.getByTestId("sessions-board-view-options-trigger").click();
    await appPage.getByTestId("sessions-board-columns-status").click();
    await expect(appPage.getByTestId("sessions-board-group-by-label-priority")).toHaveAttribute(
      "aria-checked",
      "true"
    );
    await expect(appPage.getByTestId("sessions-board-hide-children")).toHaveAttribute(
      "aria-checked",
      "true"
    );
    // Clear Status label swimlanes back to Group by -> None via keyboard.
    const noneGroupBy = appPage.getByTestId("sessions-board-group-by-none");
    await noneGroupBy.focus();
    await expect(noneGroupBy).toBeFocused();
    await appPage.keyboard.press("Enter");
    await expect(noneGroupBy).toHaveAttribute("aria-checked", "true");
    await appPage.keyboard.press("Escape");
    await expect(activeBoardFrame.getByTestId("sessions-board-label-lanes")).toHaveCount(0);
    await expect(activeBoardFrame.getByTestId(`session-board-card-${parent}`)).toBeVisible();
    await expect(activeBoardFrame.getByTestId(`session-board-card-${child}`)).toHaveCount(0);

    // Status mode Sort by -> Labels -> Priority orders labeled root ahead of unlabeled roots.
    const sortByPriorityReq = appPage.waitForResponse(response => {
      const url = new URL(response.url());
      return (
        url.pathname === "/api/sessions" &&
        url.searchParams.get("sort") === "label" &&
        url.searchParams.get("label_sort_group") === grp.group.id &&
        response.ok()
      );
    });
    await activeBoardFrame.getByTestId("sessions-board-view-options-trigger").click();
    const sortLabelsTrigger = appPage.getByTestId("sessions-board-sort-labels");
    await sortLabelsTrigger.hover();
    await sortLabelsTrigger.focus();
    await appPage.keyboard.press("ArrowRight");
    await appPage.getByTestId("sessions-board-sort-label-priority").click();
    await sortByPriorityReq;
    // Escape closes Labels first. Close View options before the next interaction.
    await appPage.keyboard.press("Escape");
    await expect(sortLabelsTrigger).toHaveAttribute("aria-expanded", "false");
    const options = activeBoardFrame.getByTestId("sessions-board-view-options-trigger");
    await expect(options).toHaveAttribute("aria-expanded", "true");
    await appPage.keyboard.press("Escape");
    await expect(options).toHaveAttribute("aria-expanded", "false");
    const doneCards = column(activeBoardFrame, "done").locator(
      '[data-testid^="session-board-card-sess-"]'
    );
    await expect(doneCards.first()).toHaveAttribute("data-testid", `session-board-card-${parent}`);

    const path = `/api/workspaces/${workspace.id}/sessions/${parent}/labels?profile=default`;
    const beforeFlags = await runtime.requestJSON<{ revision: string; catalog_revision: string }>(
      path
    );
    await runtime.requestJSON(path, {
      method: "PATCH",
      body: JSON.stringify({
        expected_revision: beforeFlags.revision,
        catalog_revision: beforeFlags.catalog_revision,
        add: [ids.Reference, ids.Focus],
      }),
    });
    await options.click();
    await expect(options).toHaveAttribute("aria-expanded", "true");
    const flagsGroupBy = appPage.getByTestId("sessions-board-group-by-label-flags");
    await flagsGroupBy.click();
    await expect(flagsGroupBy).toHaveAttribute("aria-checked", "true");
    await appPage.keyboard.press("Escape");
    const laneCard = (id: string) =>
      labelLanes
        .getByTestId(`sessions-board-label-lane-${id}`)
        .getByTestId(`session-board-card-${parent}`);
    await expect(laneCard(ids.Reference!)).toBeVisible();
    await expect(laneCard(ids.Focus!)).toBeVisible();
    await expect(laneCard("none")).toHaveCount(0);
    await laneCard(ids.Focus!).click({ modifiers: ["ControlOrMeta"] });
    await expect(laneCard(ids.Focus!)).toHaveAttribute("aria-pressed", "true");
    await expect(laneCard(ids.Reference!)).toHaveAttribute("aria-pressed", "false");
    await laneCard(ids.Focus!).click();

    await options.click();
    await appPage.getByTestId("sessions-board-columns-label-flags").click();
    await appPage.keyboard.press("Escape");
    const flagsColumn = (id: string) => activeBoardFrame.getByTestId(`board-label-column-${id}`);
    const flagsCard = (id: string) => flagsColumn(id).getByTestId(`board-label-card-${parent}`);
    await expect(flagsCard(ids.Reference!)).toBeVisible();
    await expect(flagsCard(ids.Focus!)).toBeVisible();
    await expect(activeBoardFrame.getByTestId("board-label-column-count-none")).toHaveText("3");
    await flagsCard(ids.Focus!).dragTo(flagsColumn(ids.Dogfood!));
    await expect(flagsCard(ids.Dogfood!)).toBeVisible();
    await expect(flagsCard(ids.Focus!)).toHaveCount(0);
    await expect(flagsCard(ids.Reference!)).toBeVisible();
    await activeBoardFrame
      .getByTestId("board-label-notice")
      .getByRole("button", { name: "Dismiss" })
      .click();
    await flagsCard(ids.Dogfood!).dragTo(flagsColumn(ids.Reference!));
    await expect(flagsCard(ids.Dogfood!)).toHaveCount(0);
    await expect(flagsCard(ids.Reference!)).toHaveCount(1);
    await activeBoardFrame
      .getByTestId("board-label-notice")
      .getByRole("button", { name: "Dismiss" })
      .click();
    await flagsCard(ids.Reference!).dragTo(flagsColumn("none"));
    await expect(activeBoardFrame.getByTestId("board-label-column-count-none")).toHaveText("4");
    const afterFlags = await runtime.requestJSON<{ label_ids: string[] }>(path);
    expect(afterFlags.label_ids.sort()).toEqual([ids.High, ids.Release].sort());
  } finally {
    if (!appPage.isClosed()) {
      await appPage.unroute("**/api/sessions**", boardRoutes);
    }
  }
});

test("agent-reach E2E-003: the window shows List, Kanban and the map in three styles, and a reload keeps them", async ({
  page,
  runtime,
}) => {
  await page.setViewportSize({ width: 1600, height: 1000 });
  const workspace = await resolveWorkspace(runtime);
  const sessionId = await createLiveSession(runtime, workspace.id, "Plan the release");
  const { frame } = await openBoardPage(page, runtime, sessionId);
  const view = frame.getByRole("group", { name: "View" });
  const button = (name: string) => view.getByRole("button", { name });

  await test.step("The pointer changes the view and the style", async () => {
    await button("List").click();
    await expect(frame.locator(`[data-testid$="-session-${sessionId}"]`)).toBeVisible();
    await switchToKanban(frame);
    await expect(frame.getByTestId(`session-board-card-${sessionId}`)).toBeVisible();
    await button("Map").click();
    const map = await mapInStyle(page, "offices");
    await expect(map.getByRole("button", { name: /^Plan the release\./ })).toBeVisible();
    for (const style of ["islands", "city"] as const) {
      const styled = await pickMapStyle(page, style);
      await expect(styled.getByRole("button", { name: /^Plan the release\./ })).toBeVisible();
    }
  });

  await test.step("A reload keeps the view and the style", async () => {
    await page.reload({ waitUntil: "domcontentloaded" });
    await expect(button("Map")).toHaveAttribute("aria-pressed", "true");
    await mapInStyle(page, "city");
  });

  await test.step("The keyboard changes the view and the style, and opens a session", async () => {
    await button("Kanban").focus();
    await page.keyboard.press("Enter");
    await expect(frame.getByTestId("sessions-board")).toBeVisible();
    await button("Map").focus();
    await page.keyboard.press("Enter");
    await mapInStyle(page, "city");

    await page.getByTestId("fleet-style-picker").focus();
    await page.keyboard.press("Enter");
    await expect(page.getByTestId("fleet-style-city")).toBeFocused();
    await page.keyboard.press("ArrowRight");
    await expect(page.getByTestId("fleet-style-islands")).toBeFocused();
    await page.keyboard.press("Escape");
    await expect(page.getByTestId("fleet-style-picker")).toBeFocused();
    const map = await mapInStyle(page, "islands");

    await map.focus();
    await page.keyboard.press("Tab");
    const character = map.getByRole("button", { name: /^Plan the release\./ });
    await expect(character).toBeFocused();
    await page.keyboard.press("Enter");
    const drawer = frame.getByRole("dialog", { name: "Plan the release" });
    await expect(drawer).toBeVisible();
    await page.keyboard.press("Escape");
    await expect(drawer).toHaveCount(0);
    await expect(character).toBeFocused();
  });

  await test.step("The map speaks the second language", async () => {
    await page.locator('[data-slot="os-rail-language"]').click();
    await page.getByRole("option", { name: "Português (Brasil)", exact: true }).click();
    await expect(frame.getByRole("region", { name: "Mapa dos seus computadores" })).toBeVisible();
    await expect(page.getByTestId("fleet-style-picker")).toHaveAccessibleName(/Ilhas$/);
  });
});

test("agent-reach E2E-003: the map shows two computers, their teams, their agents and a message in each style", async ({
  appPage,
  runtime,
}, testInfo) => {
  test.setTimeout(180_000);
  await appPage.setViewportSize({ width: 1600, height: 1000 });
  await ensureProjectWorkspace(appPage, runtime);
  const workspace = await resolveWorkspace(runtime);
  const id = await createLiveSession(runtime, workspace.id, "Ship the new checkout");
  const { session: lead } = await runtime.requestJSON<{ session: SessionPayload }>(
    `/api/workspaces/${workspace.id}/sessions/${id}`
  );
  await serveTwoComputers(appPage, runtime, lead);

  for (const theme of ["dark", "light"] as const) {
    await chooseTheme(appPage, runtime, theme);
    // Each scope has its own desktop, so the scope changes before the window opens.
    await setGlobalScope(appPage, true);
    await appPage.goto(runtime.url("/sessions"), { waitUntil: "domcontentloaded" });
    const frame = appWindow(appPage, "session");
    await frame.getByRole("group", { name: "View" }).getByRole("button", { name: "Map" }).click();
    for (const style of MAP_STYLES) {
      const map = await pickMapStyle(appPage, style);
      await expect(map.locator(".fv-place")).toHaveCount(2);
      const leader = map.getByRole("button", { name: /^Ship the new checkout\./ });
      const child = map.getByRole("button", { name: /^Write the payment tests\./ });
      await expect(leader).toBeVisible();
      await expect(child).toHaveCount(0);
      await expect(
        map.getByRole("button", { name: /^Lookout\..*Always-on agent\..*On studio\.$/ })
      ).toBeVisible();
      await expect(map.getByRole("button", { name: "Keep it" })).toBeVisible();
      await expect(map.locator('.fv-link[data-type="message"]')).not.toHaveCount(0);
      await attachPicture(frame, testInfo, `map-${style}-${theme}`);

      // The room of the team has a character for each session. Escape goes back to the teams.
      await leader.focus();
      await appPage.keyboard.press("Enter");
      const trail = frame.getByRole("navigation", { name: "Where you are" });
      await expect(trail).toContainText("Ship the new checkout");
      await expect(child).toBeVisible();
      await attachPicture(frame, testInfo, `room-${style}-${theme}`);
      await appPage.keyboard.press("Escape");
      await expect(trail).toHaveCount(0);
      await expect(child).toHaveCount(0);
    }
  }
});
