import type { APIResponse, Page, Route } from "@playwright/test";
import type { BrowserRuntime } from "../fixtures/runtime";
import {
  appWindow,
  closeAppWindow,
  openAppWindow as openDockApp,
  sessionWindow,
  setGlobalScope,
  switchWorkspace,
  windowID,
  windowPane,
} from "../fixtures/os-navigation";
import {
  type SettingsRestartAction,
  type WindowManagerCommandResult,
  type WindowRoute,
  browserClientId,
  browserLifecycleAgent,
  currentRoute,
  desktopTabIds,
  executeWindowManagerCommand,
  moveWindowFromCLI,
  nodeWindowIds,
  openSessionWindowInAuthority,
  osShellRuntimeOptions,
  pollRestartStatus,
  runWindowManagerCLI,
  showTab,
  splitWindowBeside,
  tabForWindow,
  windowManagerPath,
  windowManagerSnapshot,
} from "../fixtures/os-shell-wm";
import {
  createNamedSession,
  createPaletteLoop,
  createSessionFromMenubar,
  createShellAutomationJob,
  focusWindow,
  openPeerPage,
  openSessionsCatalog,
  prepareProjectShell,
  prepareShell,
  sessionHistoryContains,
} from "../fixtures/os-shell-helpers";
import { osShellSelectors } from "../fixtures/selectors";
import { expect, test } from "../fixtures/test";

test.use({ runtimeOptions: osShellRuntimeOptions });

test("E2E-001 / E2E-014: fresh boot shows an empty desktop and a CLI move splits two tabs live", async ({
  appPage,
  runtime,
}) => {
  const workspace = await prepareShell(appPage, runtime);
  const shell = osShellSelectors(appPage);

  await test.step("E2E-001: fresh boot renders the default desktop empty, with no tab (#1799)", async () => {
    await expect(appPage.getByRole("navigation", { name: "Dock" })).toBeVisible();
    await expect(appPage.getByRole("banner", { name: "System bar" })).toBeVisible();
    expect(
      await appPage.evaluate(() => {
        const overlay = Reflect.get(navigator, "windowControlsOverlay") as
          | { visible: boolean }
          | undefined;
        return overlay?.visible ?? false;
      })
    ).toBe(false);
    await expect(
      appPage.getByRole("button", { name: "Desktop 1 of 1: Desktop 1" })
    ).toHaveAttribute("aria-current", "page");

    const snapshot = await windowManagerSnapshot(runtime, workspace.id);
    expect(snapshot.version).toBe(6);
    expect(snapshot.revision).toBe(0);
    expect(snapshot.desktops.map(desktop => [desktop.id, desktop.name])).toEqual([
      ["desktop-default", "Desktop 1"],
    ]);
    expect(Object.keys(snapshot.windows)).toEqual([]);
    expect(desktopTabIds(snapshot, "desktop-default")).toEqual([]);
    // The strip shows only its `+`; the desk itself invites a destination.
    await expect(shell.tabs).toHaveCount(0);
    await expect(appPage.locator('[data-slot="os-tab-new"]')).toBeVisible();
    await expect(appPage.getByTestId("os-desk-empty")).toBeVisible();

    const legacy = await fetch(
      runtime.url(`/api/workspaces/${encodeURIComponent(workspace.id)}/desktop-state`)
    );
    expect(legacy.status).toBe(404);
  });

  await test.step("E2E-014: a CLI window move splits two tabs into one, rendered live", async () => {
    const loops = await openDockApp(appPage, "Loops", "loops");
    const loopsID = await windowID(loops);
    // A window that joins another tab's split keeps its pane: the same element, never a remount
    // of its app (a peer converging on a split would otherwise pay a full app startup). The probe
    // is set while the pane is shown; the locator only matches a shown pane.
    await loops.evaluate(element => Reflect.set(element, "__mountProbe", true));
    const agents = await openDockApp(appPage, "Agents", "agents");
    const agentsID = await windowID(agents);
    await expect(loops).toBeHidden();

    await moveWindowFromCLI(runtime, workspace.id, loopsID, agentsID, "right");

    await expect
      .poll(async () => {
        const tab = tabForWindow(await windowManagerSnapshot(runtime, workspace.id), agentsID);
        return tab?.root.kind === "split" ? nodeWindowIds(tab.root) : null;
      })
      .toEqual([agentsID, loopsID]);
    await expect(loops).toBeVisible();
    await expect(agents).toBeVisible();
    const [agentsBox, loopsBox] = await Promise.all([agents.boundingBox(), loops.boundingBox()]);
    if (!agentsBox || !loopsBox) throw new Error("split members must have visible bounds");
    expect(agentsBox.x + agentsBox.width).toBeLessThanOrEqual(loopsBox.x + 1);
    expect(await loops.evaluate(element => Reflect.get(element, "__mountProbe"))).toBe(true);
  });
});

test("E2E-136 / ENG-136: Session menu owns the catalog while the dock creates or focuses sessions", async ({
  appPage,
  runtime,
}) => {
  const workspace = await prepareShell(appPage, runtime);
  await switchWorkspace(appPage, workspace.id, workspace.name);
  await expect(appPage.getByRole("button", { name: /^Desktop 1 of 1:/ })).toBeEnabled();
  const sessionsDockButton = appPage.getByRole("button", { name: "Sessions", exact: true });

  await openSessionsCatalog(appPage);
  const sessionsModal = appPage.getByTestId("os-sessions-modal");
  await expect(sessionsModal).toBeVisible();
  await appPage.keyboard.press("Escape");
  await expect(sessionsModal).toHaveCount(0);

  await sessionsDockButton.click();
  const createDialog = appPage.getByTestId("session-create-dialog");
  await expect(createDialog).toBeVisible();
  await appPage.keyboard.press("Escape");
  await expect(createDialog).toHaveCount(0);

  const session = await createNamedSession(runtime, workspace.id, "Dock focus target");
  await expect
    .poll(async () => {
      const payload = await runtime.requestJSON<{ sessions: { id: string }[] }>(
        `/api/sessions?workspace_id=${encodeURIComponent(workspace.id)}`
      );
      return payload.sessions.some(row => row.id === session.id);
    })
    .toBe(true);
  await sessionsDockButton.click();
  const seededWindow = sessionWindow(appPage, session.id);
  await expect(seededWindow).toBeVisible();
  await expect(createDialog).toHaveCount(0);

  // Another tab takes the view; the dock brings the session's tab back and focuses it.
  await openDockApp(appPage, "Loops", "loops");
  await expect(seededWindow).toBeHidden();
  await sessionsDockButton.click();
  await expect(seededWindow).toBeVisible();
  await expect(windowPane(seededWindow)).toHaveAttribute("data-focused", "");
});

test("E2E-825: a new session lands in the existing Session window instead of opening another", async ({
  appPage,
  runtime,
}) => {
  const workspace = await prepareShell(appPage, runtime);
  const seeded = await createNamedSession(runtime, workspace.id, "Reused window seed");
  await appPage.goto(
    runtime.url(
      `/agents/${encodeURIComponent(browserLifecycleAgent)}/sessions/${encodeURIComponent(seeded.id)}`
    ),
    { waitUntil: "domcontentloaded" }
  );
  const seededWindow = sessionWindow(appPage, seeded.id);
  await expect(seededWindow).toBeVisible();
  const hostID = await windowID(seededWindow);
  const sessionWindows = appPage.locator('[data-slot="os-window-surface"][data-app="session"]');
  const hostWindow = appPage.getByTestId(`os-window-${hostID}`);

  // Focused Session window: the new session replaces the conversation in place, focus stays.
  const first = await createSessionFromMenubar(appPage);
  await expect(sessionWindow(appPage, first)).toBeVisible();
  expect(await windowID(sessionWindow(appPage, first))).toBe(hostID);
  await expect(sessionWindow(appPage, seeded.id)).toHaveCount(0);
  await expect(sessionWindows).toHaveCount(1);
  await expect(windowPane(hostWindow)).toHaveAttribute("data-focused", "");

  // Session window in a background tab: its tab comes forward with the new session.
  const loops = await openDockApp(appPage, "Loops", "loops");
  await expect(windowPane(loops)).toHaveAttribute("data-focused", "");
  const second = await createSessionFromMenubar(appPage);
  await expect(sessionWindow(appPage, second)).toBeVisible();
  expect(await windowID(sessionWindow(appPage, second))).toBe(hostID);
  await expect(sessionWindows).toHaveCount(1);
  await expect(windowPane(hostWindow)).toHaveAttribute("data-focused", "");

  await expect
    .poll(
      async () => (await windowManagerSnapshot(runtime, workspace.id)).windows[hostID]?.instance_key
    )
    .toBe(second);
});

test("E2E-005: a direct loop detail deep link returns to the catalog with Back", async ({
  appPage,
  runtime,
}) => {
  const workspace = await prepareShell(appPage, runtime);
  const loopName = "deep-link-loop";
  await createPaletteLoop(runtime, workspace.id, loopName);
  await appPage.goto(runtime.url("/loops"), { waitUntil: "domcontentloaded" });
  await expect(appWindow(appPage, "loops")).toBeVisible();

  await appPage.goto(runtime.url(`/loops/${encodeURIComponent(loopName)}`), {
    waitUntil: "domcontentloaded",
  });
  const loopsWindow = appWindow(appPage, "loops");
  await expect(loopsWindow.getByTestId("loop-detail")).toBeVisible();
  const windowPath = loopsWindow.getByRole("navigation", { name: "Window path" });
  await expect(windowPath.getByRole("button", { name: "Loops", exact: true })).toBeVisible();
  await expect(loopsWindow.locator('[data-slot="topbar-title"]')).toContainText(loopName);
  await expect(windowPath).not.toContainText(/^compozy\b/);

  await appPage.goBack({ waitUntil: "domcontentloaded" });
  await expect(appPage).toHaveURL(/\/loops$/);
  await expect(loopsWindow.getByTestId("loop-catalog")).toBeVisible();
});

test("Issue 1655: dock Files writes one history entry and one Back returns to the window it left", async ({
  appPage,
  runtime,
}) => {
  await prepareProjectShell(appPage, runtime);
  const loops = await openDockApp(appPage, "Loops", "loops");
  await expect(windowPane(loops)).toHaveAttribute("data-focused", "");
  await expect(appPage).toHaveURL(/\/loops$/);

  // Files is not open yet, then it is: both open-or-focus paths write exactly one entry.
  for (const pass of ["opens", "focuses"]) {
    const files = await openDockApp(appPage, "Files", "files");
    await expect(windowPane(files), pass).toHaveAttribute("data-focused", "");
    await expect(appPage).toHaveURL(/\/files(?:\/|$|\?)/);

    await appPage.goBack({ waitUntil: "domcontentloaded" });
    await expect(appPage, pass).toHaveURL(/\/loops$/);
    await expect(windowPane(appWindow(appPage, "loops")), pass).toHaveAttribute("data-focused", "");
  }
});

test("Issue 2255: Forward to focused Settings retains a later Vault focus across the Terminal reply", async ({
  appPage,
  runtime,
}) => {
  const project = await prepareProjectShell(appPage, runtime);
  const shell = osShellSelectors(appPage);
  const terminal = await prepareTerminalHistory(appPage, runtime, project.id);
  const client = await browserClientId(appPage);
  const focus = async (id: string) => {
    const result = await executeWindowManagerCommand(
      runtime,
      "global",
      {
        commandId: "window.focus",
        payload: { window_id: id, direction: "" },
      },
      client
    );
    expect(result.applied).toBe(true);
    await expect(shell.window(id)).toHaveAttribute("data-focused", "");
  };

  await terminal.whileBinding(async () => {
    await focus(terminal.settings);
    await expect.poll(() => currentRoute(appPage)).toEqual(terminal.route);
    await appPage.goForward({ waitUntil: "commit" });
    await expect(appPage).toHaveURL(/\/settings\/general$/);
    await expect(shell.window(terminal.settings)).toHaveAttribute("data-focused", "");
    await focus(terminal.vault);
    await expect(appPage).toHaveURL(/\/settings\/general$/);
  });

  await expect(appPage).toHaveURL(/\/vault$/);
  await expect(shell.window(terminal.vault)).toHaveAttribute("data-focused", "");
  await appPage.goBack({ waitUntil: "commit" });
  await expect.poll(() => currentRoute(appPage)).toEqual(terminal.route);
  await expect(shell.window(terminal.id)).toHaveAttribute("data-focused", "");
  await expect(terminal.pane).toBeVisible();
  await appPage.goForward({ waitUntil: "commit" });
  await expect(appPage).toHaveURL(/\/vault$/);
  await expect(shell.window(terminal.vault)).toHaveAttribute("data-focused", "");
});

for (const order of ["before", "after"] as const) {
  test(`Issue 2255: a Terminal binding reply arriving ${order} a project tab click preserves its history`, async ({
    appPage,
    runtime,
  }) => {
    const project = await prepareProjectShell(appPage, runtime);
    const shell = osShellSelectors(appPage);
    const vault = await windowID(await openDockApp(appPage, "Vault", "vault"));
    await expect(appPage).toHaveURL(/\/vault$/);
    const settings = await openRoutingSettings(appPage, runtime, project.id);
    const terminal = await prepareTerminalHistory(appPage, runtime, project.id);

    await withHeldWindowReply(
      appPage,
      project.id,
      { command: "window.focus", windowId: settings },
      async () => {
        await terminal.whileBinding(async () => {
          await setGlobalScope(appPage, false);
          await expect(shell.window(settings)).toHaveAttribute("data-focused", "");
          await expect(appPage).toHaveURL(/\/settings\/general$/);
          await runWindowManagerCLI(runtime, [
            "window",
            "focus",
            "--workspace",
            project.id,
            "--revision",
            String((await windowManagerSnapshot(runtime, project.id)).revision),
            "--client",
            await browserClientId(appPage),
            "--id",
            vault,
          ]);
          await expect(shell.window(vault)).toHaveAttribute("data-focused", "");
          await expect(appPage).toHaveURL(/\/vault$/);
          // The click starts activation, but its POST queues behind the Terminal command.
          if (order === "after") await shell.tabOfWindow(settings).click();
        });
        if (order === "before") await shell.tabOfWindow(settings).click();
      },
      async () => {
        await expect(shell.window(settings)).toHaveAttribute("data-focused", "");
        await expect(appPage).toHaveURL(/\/vault$/);
      }
    );

    await expect(appPage).toHaveURL(/\/settings\/general$/);
    await appPage.goBack({ waitUntil: "commit" });
    await expect(appPage).toHaveURL(/\/vault$/);
    await expect(shell.window(vault)).toHaveAttribute("data-focused", "");
    await appPage.goForward({ waitUntil: "commit" });
    await expect(appPage).toHaveURL(/\/settings\/general$/);
    await expect(shell.window(settings)).toHaveAttribute("data-focused", "");
  });
}

test("E2E-007: window.navigate preserves detail and search across peers, reload, and restart", async ({
  appPage,
  browser,
  runtime,
}) => {
  const workspace = await prepareShell(appPage, runtime);
  const job = await createShellAutomationJob(runtime, "durable-route-job");
  const automations = await openDockApp(appPage, "Automations", "automations");
  const automationsID = await windowID(automations);
  const peer = await openPeerPage(browser, runtime);
  try {
    const clientId = await browserClientId(appPage);
    const pathname = `/automations/jobs/${encodeURIComponent(job.id)}`;
    const search = { start: "schedule", scope: "global" };
    await runWindowManagerCLI(runtime, [
      "window",
      "navigate",
      "--workspace",
      workspace.id,
      "--revision",
      String((await windowManagerSnapshot(runtime, workspace.id)).revision),
      "--client",
      clientId,
      "--id",
      automationsID,
      "--pathname",
      pathname,
      "--search-json",
      JSON.stringify(search),
    ]);

    await expect
      .poll(
        async () =>
          (await windowManagerSnapshot(runtime, workspace.id)).windows[automationsID]?.route
      )
      .toEqual({ pathname, search });
    await expect(automations.locator('[data-slot="topbar-crumbs"]')).toContainText(job.name);
    await expect(automations.getByTestId("automation-detail-panel")).toContainText(job.id);
    const peerAutomations = appWindow(peer, "automations");
    await expect(peerAutomations.locator('[data-slot="topbar-crumbs"]')).toContainText(job.name);
    await expect(peerAutomations.getByTestId("automation-detail-panel")).toContainText(job.id);
    await expect.poll(() => currentRoute(appPage)).toEqual({ pathname, search });

    await appPage.reload({ waitUntil: "domcontentloaded" });
    const reloadedAutomations = appWindow(appPage, "automations");
    await expect(reloadedAutomations.locator('[data-slot="topbar-crumbs"]')).toContainText(
      job.name
    );
    await expect(reloadedAutomations.getByTestId("automation-detail-panel")).toContainText(job.id);
    await expect.poll(() => currentRoute(appPage)).toEqual({ pathname, search });
    const restartLocation = appPage.url();

    const restart = await runtime.requestJSON<SettingsRestartAction>(
      "/api/settings/actions/restart",
      { method: "POST", body: "{}" }
    );
    await expect
      .poll(() => pollRestartStatus(runtime, restart.status_url), { timeout: 45_000 })
      .toBe("ready");
    await appPage.reload({ waitUntil: "domcontentloaded" });
    await expect(appPage).toHaveURL(restartLocation);
    const restartedAutomations = appWindow(appPage, "automations");
    await expect(restartedAutomations.locator('[data-slot="topbar-crumbs"]')).toContainText(
      job.name
    );
    await expect(restartedAutomations.getByTestId("automation-detail-panel")).toContainText(job.id);
    await expect.poll(() => currentRoute(appPage)).toEqual({ pathname, search });
    await expect
      .poll(
        async () =>
          (await windowManagerSnapshot(runtime, workspace.id)).windows[automationsID]?.route
      )
      .toEqual({ pathname, search });
  } finally {
    await peer.context().close();
  }
});

test("E2E-006: visible session windows stream without focus and catch up after restore", async ({
  appPage,
  runtime,
}) => {
  const workspace = await prepareShell(appPage, runtime);
  await switchWorkspace(appPage, workspace.id, workspace.name);
  await expect(appPage.getByRole("button", { name: /^Desktop 1 of 1:/ })).toBeEnabled();
  const primary = await createNamedSession(runtime, workspace.id, "Primary observer");
  const secondary = await createNamedSession(runtime, workspace.id, "Secondary responder");

  await openSessionsCatalog(appPage);
  const sessionsModal = appPage.getByTestId("os-sessions-modal");
  await sessionsModal.getByTestId(`os-sessions-modal-session-${primary.id}`).first().click();
  await expect(sessionsModal).toHaveCount(0);
  await expect(sessionWindow(appPage, primary.id)).toBeVisible();
  const secondaryWindowID = await openSessionWindowInAuthority(runtime, workspace.id, secondary);

  const primaryWindow = sessionWindow(appPage, primary.id);
  const secondaryWindow = sessionWindow(appPage, secondary.id);
  await expect(primaryWindow).toBeVisible();
  const primaryWindowID = await windowID(primaryWindow);
  // The secondary window joins the primary's tab as the right half of a split.
  await splitWindowBeside(runtime, workspace.id, secondaryWindowID, primaryWindowID, "right");
  await expect(secondaryWindow).toBeVisible();

  const [primaryBox, secondaryBox] = await Promise.all([
    primaryWindow.boundingBox(),
    secondaryWindow.boundingBox(),
  ]);
  if (!primaryBox || !secondaryBox) throw new Error("session windows must have visible bounds");
  expect(primaryBox.x + primaryBox.width).toBeLessThanOrEqual(secondaryBox.x);

  const primaryComposer = primaryWindow.getByRole("textbox", { name: "Session prompt" });
  const primaryTranscript = primaryWindow.getByTestId("chat-view");
  await primaryComposer.fill("observe primary stream");
  await primaryComposer.press("Enter");
  await expect(primaryTranscript).toContainText("Primary stream is warming up.");
  const parkedScrollTop = await primaryTranscript.evaluate(element => {
    const viewport = element as HTMLElement;
    if (viewport.scrollHeight <= viewport.clientHeight) return -1;
    // A reader gesture hands the transcript over; a bare scroll alone keeps following.
    viewport.dispatchEvent(new WheelEvent("wheel", { deltaY: -120 }));
    viewport.scrollTop = Math.max(
      1,
      Math.floor((viewport.scrollHeight - viewport.clientHeight) / 3)
    );
    viewport.dispatchEvent(new Event("scroll"));
    return viewport.scrollTop;
  });
  expect(parkedScrollTop).toBeGreaterThan(0);

  const secondaryComposer = secondaryWindow.getByRole("textbox", { name: "Session prompt" });
  const secondaryTranscript = secondaryWindow.getByTestId("chat-view");
  await secondaryComposer.fill("reply in secondary window");
  await secondaryComposer.press("Enter");
  await expect(secondaryTranscript).toContainText("Secondary stream started.");
  await expect(secondaryTranscript).toContainText("Secondary stream completed independently.");
  await expect(windowPane(secondaryWindow)).toHaveAttribute("data-focused", "");
  await expect(windowPane(primaryWindow)).not.toHaveAttribute("data-focused", "");
  await expect(primaryTranscript).toContainText(
    "Primary stream event arrived while the window was visible and unfocused."
  );
  await expect
    .poll(() => primaryTranscript.evaluate(element => element.scrollTop))
    .toBe(parkedScrollTop);

  // Another tab takes the view: the split stays mounted but hidden.
  await openDockApp(appPage, "Loops", "loops");
  await expect(primaryWindow).toHaveCount(1);
  await expect(primaryWindow).toBeHidden();
  await expect
    .poll(() => sessionHistoryContains(runtime, workspace.id, primary.id, "arrived while"))
    .toBe(true);

  await openSessionsCatalog(appPage);
  const restoredModal = appPage.getByTestId("os-sessions-modal");
  await restoredModal.getByTestId(`os-sessions-modal-session-${primary.id}`).first().click();
  const restoredPrimary = sessionWindow(appPage, primary.id);
  await expect(restoredPrimary).toBeVisible();
  await expect(restoredPrimary.getByTestId("chat-view")).toContainText(
    "Primary stream event arrived while the window was minimized."
  );
});

test("Issue 843: each session window owns its sessions rail across ⌘B, reload, and close", async ({
  appPage,
  runtime,
}) => {
  // Each half of the split must stay above the 720px phone layout, where the rail is inline.
  await appPage.setViewportSize({ width: 1680, height: 900 });
  const workspace = await prepareShell(appPage, runtime);
  await expect(appPage.getByRole("button", { name: /^Desktop 1 of 1:/ })).toBeEnabled();
  const left = await createNamedSession(runtime, workspace.id, "Left rail owner");
  const right = await createNamedSession(runtime, workspace.id, "Right rail owner");
  const leftWindowID = await openSessionWindowInAuthority(runtime, workspace.id, left);
  const rightWindowID = await openSessionWindowInAuthority(runtime, workspace.id, right);
  await splitWindowBeside(runtime, workspace.id, rightWindowID, leftWindowID, "right");
  await showTab(appPage, runtime, workspace.id, leftWindowID);
  const leftWindow = sessionWindow(appPage, left.id);
  const rightWindow = sessionWindow(appPage, right.id);
  const leftRail = leftWindow.getByTestId("session-sidebar");
  const rightRail = rightWindow.getByTestId("session-sidebar");
  await expect(leftRail).toBeVisible();
  await expect(rightRail).toBeVisible();

  // ⌘B toggles the focused window's rail only.
  await focusWindow(appPage, leftWindow);
  await expect(windowPane(leftWindow)).toHaveAttribute("data-focused", "");
  await appPage.keyboard.press("ControlOrMeta+B");
  await expect(leftRail).toBeHidden();
  await expect(rightRail).toBeVisible();

  // The in-window toggle is just as local.
  const rightToggle = rightWindow.getByTestId("session-sidebar-toggle");
  await rightToggle.click();
  await expect(rightRail).toBeHidden();
  await rightToggle.click();
  await expect(rightRail).toBeVisible();
  await expect(leftRail).toBeHidden();

  // A reload restores each window's own rail.
  await appPage.reload({ waitUntil: "domcontentloaded" });
  await expect(rightRail).toBeVisible();
  await expect(leftWindow).toBeVisible();
  await expect(leftRail).toBeHidden();

  // Closing a window drops its persisted rail state; the survivor keeps its own.
  await closeAppWindow(appPage, leftWindow);
  await rightToggle.click();
  await expect(rightRail).toBeHidden();
  await expect
    .poll(() => persistedSessionRailScopes(appPage))
    .toEqual(expect.arrayContaining([rightWindowID]));
  expect(await persistedSessionRailScopes(appPage)).not.toContain(leftWindowID);
});

/** Window scopes holding sessions-rail state in the persisted per-window store. */
async function persistedSessionRailScopes(page: Page): Promise<string[]> {
  return await page.evaluate(() => {
    const raw = window.localStorage.getItem("compozy:session:sidebar:v1");
    if (raw === null) return [];
    const parsed = JSON.parse(raw) as { context?: { byScope?: Record<string, unknown> } };
    return Object.keys(parsed.context?.byScope ?? {});
  });
}

/** Hold one real browser reply after the daemon has applied the command and published its frame. */
async function withHeldWindowReply(
  page: Page,
  workspaceId: string,
  target:
    | { command: "window.focus"; windowId: string }
    | { command: "window.navigate"; windowId: string; route: WindowRoute },
  trigger: () => Promise<unknown>,
  whileHeld: (result: WindowManagerCommandResult) => Promise<void>
) {
  const { command, windowId } = target;
  const commands = `**${windowManagerPath(workspaceId)}/commands*`;
  const clientId = await browserClientId(page);
  let accepting = true;
  let held: Route | undefined;
  let reply: APIResponse | undefined;
  const intercept = (route: Route) => {
    const request = route.request();
    if (!accepting || held || request.method() !== "POST") return route.fallback();
    const body = request.postDataJSON() as {
      client_id: string;
      command_id: string;
      payload: { window_id?: string; route?: WindowRoute; instance_key?: string };
    };
    if (
      body.client_id !== clientId ||
      body.command_id !== command ||
      body.payload.window_id !== windowId ||
      (target.command === "window.navigate" &&
        (body.payload.instance_key !== undefined ||
          body.payload.route?.pathname !== target.route.pathname ||
          body.payload.route?.search.workspace !== target.route.search.workspace))
    ) {
      return route.fallback();
    }
    held = route;
  };
  await page.route(commands, intercept);
  try {
    await trigger();
    await expect
      .poll(() => Boolean(held), { message: `Expected ${command} for ${windowId}` })
      .toBe(true);
    reply = await held!.fetch();
    expect(reply.ok()).toBe(true);
    const result = (await reply.json()) as WindowManagerCommandResult;
    expect(result).toMatchObject({
      applied: true,
      snapshot: { workspace_id: workspaceId },
      client: { client_id: clientId, focused_window_id: windowId },
    });
    await whileHeld(result);
  } finally {
    accepting = false;
    // Unrouting first would send the paused POST a second time.
    try {
      if (held) {
        if (reply) await held.fulfill({ response: reply });
        else await held.abort();
      }
    } finally {
      await Promise.all([page.unroute(commands, intercept), reply?.dispose()]);
    }
  }
  // A command that expired while held would test a lost reply.
  const delivered = await held!.request().response();
  expect(await delivered?.json()).toMatchObject({ applied: true });
}

async function openRoutingSettings(page: Page, runtime: BrowserRuntime, workspaceId: string) {
  const id = await windowID(await openDockApp(page, "Settings", "settings"));
  // Wait for the /settings redirect to be persisted before leaving this tab.
  await expect(page).toHaveURL(/\/settings\/general$/);
  await expect
    .poll(
      async () => (await windowManagerSnapshot(runtime, workspaceId)).windows[id]?.route.pathname
    )
    .toBe("/settings/general");
  return id;
}

async function prepareTerminalHistory(page: Page, runtime: BrowserRuntime, projectId: string) {
  const [registration] = await Promise.all([
    page.waitForResponse(
      response =>
        response.request().method() === "POST" &&
        new URL(response.url()).pathname === `${windowManagerPath("global")}/clients`
    ),
    setGlobalScope(page, true),
  ]);
  expect(registration.ok()).toBe(true);
  await expect(page.getByTestId("os-desk-empty")).toBeVisible();
  const vault = await windowID(await openDockApp(page, "Vault", "vault"));
  await expect(page).toHaveURL(/\/vault$/);

  await page
    .locator('[data-slot="os-dock"]:visible, [data-slot="os-dock-tabbar"]:visible')
    .getByRole("button", { name: "Terminal" })
    .click();
  await page.getByRole("dialog").getByTestId(`terminal-launcher-new-${projectId}`).click();
  const terminal = appWindow(page, "terminal");
  await expect(terminal).toHaveAttribute("data-instance-key", /^term-/);
  const instance = await terminal.getAttribute("data-instance-key");
  if (!instance) throw new Error("The launcher must open a running terminal");
  const id = await windowID(terminal);
  const route = {
    pathname: `/terminal/${encodeURIComponent(instance)}`,
    search: { workspace: projectId },
  };
  const pane = terminal.getByTestId(`terminal-pane-${instance}`);
  await expect(pane).toBeVisible();
  await expect.poll(() => currentRoute(page)).toEqual(route);

  const settings = await openRoutingSettings(page, runtime, "global");

  // Keep Back's original, bound entry while the aggregate resolves an ID-only open.
  // The focus frame makes Terminal visible before its HTTP reply. Its owner lookup
  // queues a search-only navigation behind that reply.
  const clientId = await browserClientId(page);
  const backAndResolveOwner = () =>
    withHeldWindowReply(
      page,
      "global",
      { command: "window.focus", windowId: id },
      () => page.goBack({ waitUntil: "commit" }),
      async () => {
        await expect(terminal).toHaveAttribute("data-focused", "");
        await expect.poll(() => currentRoute(page)).toEqual(route);
        await expect(pane).toBeVisible();
        // The same pane locator matches before and after the aggregate launcher.
        // Wait for the first viewer to detach so the old one cannot satisfy both waits.
        const viewer = await pane.elementHandle();
        try {
          const unbound = { pathname: route.pathname, search: {} };
          const result = await executeWindowManagerCommand(
            runtime,
            "global",
            {
              commandId: "window.navigate",
              payload: { window_id: id, route: unbound },
            },
            clientId
          );
          expect(result.applied).toBe(true);
          expect(result.snapshot.windows[id]?.instance_key).toBe(instance);
          expect(result.snapshot.windows[id]?.route).toEqual(unbound);
          await expect.poll(() => viewer.evaluate(node => node.isConnected)).toBe(false);
          await expect(pane).toBeVisible();
        } finally {
          await viewer.dispose();
        }
      }
    );
  const whileBinding = (run: () => Promise<void>) =>
    withHeldWindowReply(
      page,
      "global",
      { command: "window.navigate", windowId: id, route },
      backAndResolveOwner,
      async result => {
        expect(result.snapshot.windows[id]?.instance_key).toBe(instance);
        expect(result.snapshot.windows[id]?.route).toEqual(route);
        await expect.poll(() => currentRoute(page)).toEqual(route);
        await run();
      }
    );
  return { vault, settings, id, pane, route, whileBinding };
}
