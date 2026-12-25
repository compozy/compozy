import { openAppWindow as openDockApp, sessionWindow, windowID } from "../fixtures/os-navigation";
import {
  type WindowManagerSnapshot,
  type WindowRoute,
  browserClientId,
  browserLifecycleAgent,
  desktopTabIds,
  executeWindowManagerCommand,
  openFixtureWindows,
  openSessionWindowInAuthority,
  osShellRuntimeOptions,
  tabForWindow,
  windowManagerClient,
  windowManagerSnapshot,
} from "../fixtures/os-shell-wm";
import {
  createNamedSession,
  createNamedSessionForAgent,
  createPaletteLoop,
  openSessionsCatalog,
  prepareShell,
} from "../fixtures/os-shell-helpers";
import { osShellSelectors } from "../fixtures/selectors";
import { expect, test } from "../fixtures/test";

test.use({ runtimeOptions: osShellRuntimeOptions });

test("E2E-032 (logical E2E-005): the tab shortcut creates a real destination-backed tab", async ({
  appPage,
  runtime,
}) => {
  const workspace = await prepareShell(appPage, runtime);
  const loops = await openDockApp(appPage, "Loops", "loops");
  const loopsID = await windowID(loops);
  const shell = osShellSelectors(appPage);
  const existing = new Set(
    Object.keys((await windowManagerSnapshot(runtime, workspace.id)).windows)
  );
  const freshNewTab = (snapshot: WindowManagerSnapshot) =>
    Object.values(snapshot.windows).find(
      window => window.app === "new-tab" && !existing.has(window.id)
    );
  await appPage.keyboard.press("ControlOrMeta+T");

  await expect
    .poll(async () => freshNewTab(await windowManagerSnapshot(runtime, workspace.id))?.id ?? null)
    .not.toBeNull();
  // `expect.poll` does not expose its resolved value; read the authority once
  // it is stable so the rest of the assertion remains ID-opaque.
  const snapshot = await windowManagerSnapshot(runtime, workspace.id);
  const newWindow = freshNewTab(snapshot);
  if (!newWindow) throw new Error("⌘T must create a daemon-backed new-tab window");
  const order = desktopTabIds(snapshot, "desktop-default");
  expect(order.indexOf(newWindow.tab_id)).toBe(
    order.indexOf(snapshot.windows[loopsID]?.tab_id ?? "") + 1
  );
  await expect(shell.window(newWindow.id)).toBeVisible();
  await expect(shell.window(newWindow.id).getByTestId("new-tab-empty")).toBeVisible();
  await expect(shell.tab(newWindow.tab_id)).toHaveAttribute("aria-selected", "true");
  const destinationPicker = appPage.getByTestId("os-command-palette");
  await expect(destinationPicker).toHaveAttribute("data-destination", "");
  await destinationPicker.getByPlaceholder("Open in this tab…").fill("Loops");
  await destinationPicker.getByTestId("os-palette-command-app.open.loops").click();
  await expect
    .poll(async () => {
      const current = await windowManagerSnapshot(runtime, workspace.id);
      const destination = Object.values(current.windows).find(
        window => window.app === "loops" && window.id !== loopsID
      );
      return destination !== undefined && current.windows[newWindow.id] === undefined;
    })
    .toBe(true);
  const destinationSnapshot = await windowManagerSnapshot(runtime, workspace.id);
  const destinationWindow = Object.values(destinationSnapshot.windows).find(
    window => window.app === "loops" && window.id !== loopsID
  );
  if (!destinationWindow) throw new Error("destination picker must create a fresh Loops surface");
  await expect(shell.tabOfWindow(destinationWindow.id)).toHaveAttribute("aria-selected", "true");
  // The previous-tab shortcut steps back to the tab the new one opened after.
  await appPage.keyboard.press("Control+Shift+Tab");
  await expect(shell.tabOfWindow(loopsID)).toHaveAttribute("aria-selected", "true");
});

test("E2E-033 (logical E2E-006): dock context opens a second app instance as a tab", async ({
  appPage,
  runtime,
}) => {
  const workspace = await prepareShell(appPage, runtime);
  const loops = await openDockApp(appPage, "Loops", "loops");
  const primaryID = await windowID(loops);
  await expect(loops).toBeVisible();
  const loopsDockItem = appPage
    .locator('[data-slot="os-dock"]')
    .getByRole("button", { name: "Loops", exact: true });
  await loopsDockItem.focus();
  await loopsDockItem.press("Shift+F10");
  let menu = appPage.getByTestId("os-dock-app-menu-loops");
  await expect(menu).toBeVisible();
  await menu.getByTestId("os-dock-app-menu-loops-tab").click();

  await loopsDockItem.click({ button: "right" });
  menu = appPage.getByTestId("os-dock-app-menu-loops");
  await expect(menu).toBeVisible();
  await menu.getByTestId("os-dock-app-menu-loops-tab").click();

  await expect
    .poll(async () => {
      const snapshot = await windowManagerSnapshot(runtime, workspace.id);
      return Object.values(snapshot.windows).filter(window => window.app === "loops").length;
    })
    .toBe(3);
  const snapshot = await windowManagerSnapshot(runtime, workspace.id);
  const loopIDs = Object.values(snapshot.windows)
    .filter(window => window.app === "loops")
    .map(window => window.id);
  // Every instance is its own tab of the desktop's bar.
  expect(new Set(loopIDs.map(id => snapshot.windows[id]?.tab_id)).size).toBe(3);
  const secondaryID = loopIDs.find(id => id !== primaryID);
  if (!secondaryID) throw new Error("dock context must create an independently routable tab");
  await executeWindowManagerCommand(runtime, workspace.id, {
    commandId: "window.navigate",
    payload: {
      window_id: secondaryID,
      mode: "replace",
      route: { pathname: "/loops", search: { view: "cards" } },
    },
  });
  await expect
    .poll(
      async () => (await windowManagerSnapshot(runtime, workspace.id)).windows[secondaryID]?.route
    )
    .toEqual({ pathname: "/loops", search: { view: "cards" } });
  const client = await windowManagerClient(runtime, workspace.id, await browserClientId(appPage));
  const stableLoopIDs = [...loopIDs].sort();
  const focusedIndex = stableLoopIDs.indexOf(client.focused_window_id ?? "");
  if (focusedIndex < 0) throw new Error("dock cycle requires one focused Loops instance");
  const expectedCycleID = stableLoopIDs[(focusedIndex + 1) % stableLoopIDs.length];
  if (!expectedCycleID) throw new Error("dock cycle requires a successor Loops instance");
  await loopsDockItem.click();
  await expect(osShellSelectors(appPage).tabOfWindow(expectedCycleID)).toHaveAttribute(
    "aria-selected",
    "true"
  );
});

test("Shell-rail P6: the rail opens a second app as a tab after the active one and ⌥-click splits", async ({
  appPage,
  runtime,
}) => {
  const workspace = await prepareShell(appPage, runtime);
  const dock = appPage.locator('[data-slot="os-dock"]');
  const loops = await openDockApp(appPage, "Loops", "loops");
  const loopsID = await windowID(loops);
  const agents = await openDockApp(appPage, "Agents", "agents");
  const agentsID = await windowID(agents);

  await expect
    .poll(async () => {
      const snapshot = await windowManagerSnapshot(runtime, workspace.id);
      const order = desktopTabIds(snapshot, "desktop-default");
      const loopsTab = snapshot.windows[loopsID]?.tab_id ?? "";
      const agentsTab = snapshot.windows[agentsID]?.tab_id ?? "";
      return loopsTab !== agentsTab && order.indexOf(agentsTab) === order.indexOf(loopsTab) + 1;
    })
    .toBe(true);
  const shell = osShellSelectors(appPage);
  await expect(shell.tabOfWindow(loopsID)).toBeVisible();
  await expect(shell.tabOfWindow(agentsID)).toHaveAttribute("aria-selected", "true");

  await dock.getByRole("button", { name: "Loops", exact: true }).click({ modifiers: ["Alt"] });
  let splitID = "";
  await expect
    .poll(async () => {
      const snapshot = await windowManagerSnapshot(runtime, workspace.id);
      const split = Object.values(snapshot.windows).find(
        window => window.app === "loops" && window.id !== loopsID
      );
      splitID = split?.id ?? "";
      if (split === undefined) return null;
      const tab = tabForWindow(snapshot, split.id);
      return {
        sameTab: tab !== null && tab.id === snapshot.windows[agentsID]?.tab_id,
        rootKind: tab?.root.kind,
      };
    })
    .toEqual({ sameTab: true, rootKind: "split" });
  await expect(shell.window(splitID)).toBeVisible();
  await expect(shell.window(agentsID)).toBeVisible();
});

test("E2E-034 (logical E2E-008): a pinned tab refuses Cmd+W and offers Unpin until unpinned", async ({
  appPage,
  runtime,
}) => {
  const workspace = await prepareShell(appPage, runtime);
  const [loopsID, agentsID] = await openFixtureWindows(runtime, workspace.id, ["loops", "agents"]);
  if (!loopsID || !agentsID) throw new Error("pin fixture must open two tabs");
  await executeWindowManagerCommand(runtime, workspace.id, {
    commandId: "window.pin",
    payload: { window_id: loopsID, pinned: true },
  });
  const snapshot = await windowManagerSnapshot(runtime, workspace.id);
  const loopsTab = snapshot.windows[loopsID]?.tab_id ?? "";
  const agentsTab = snapshot.windows[agentsID]?.tab_id ?? "";
  // Pinned tabs sit at the start of the bar.
  expect(desktopTabIds(snapshot, "desktop-default")[0]).toBe(loopsTab);

  const shell = osShellSelectors(appPage);
  await expect(shell.tab(loopsTab)).toHaveAttribute("data-pinned", "");
  await expect(shell.tabClose(loopsTab)).toHaveCount(0);
  await shell.tab(loopsTab).click();
  await expect(shell.window(loopsID)).toBeVisible();
  await appPage.keyboard.press("ControlOrMeta+W");
  await expect(shell.tab(loopsTab)).toBeVisible();
  await expect(shell.window(loopsID)).toBeVisible();

  await shell.tab(loopsTab).click({ button: "right" });
  await expect(appPage.getByRole("menuitem", { name: "Unpin tab" })).toBeVisible();
  await expect(appPage.getByRole("menuitem", { name: "Close tab", exact: true })).toHaveCount(0);
  // Bulk close (Close ▸ Other tabs) skips pinned tabs.
  await appPage.getByTestId(`os-tab-close-menu-${loopsTab}`).click();
  await appPage.getByRole("menuitem", { name: "Other tabs", exact: true }).click();
  await expect(shell.tab(agentsTab)).toHaveCount(0);
  await expect(shell.tab(loopsTab)).toBeVisible();

  await executeWindowManagerCommand(runtime, workspace.id, {
    commandId: "window.pin",
    payload: { window_id: loopsID, pinned: false },
  });
  await expect(shell.tab(loopsTab)).not.toHaveAttribute("data-pinned", "");
  await shell.tab(loopsTab).hover();
  await expect(shell.tabClose(loopsTab)).toHaveCount(1);
  await shell.tabClose(loopsTab).click();
  await expect(shell.tab(loopsTab)).toHaveCount(0);
});

// Invariant: opening a window adds a tab right after the opener's active tab and activates it
// for the opener (US-001). Owner: tab bar + daemon open placement; canonical suite: this file.
test("Tabs-split E2E-001: opening two sessions adds two tabs, the second active right after the first", async ({
  appPage,
  runtime,
}) => {
  const workspace = await prepareShell(appPage, runtime);
  const first = await createNamedSession(runtime, workspace.id, "First tab session");
  const second = await createNamedSession(runtime, workspace.id, "Second tab session");
  const shell = osShellSelectors(appPage);

  for (const session of [first, second]) {
    await openSessionsCatalog(appPage);
    const sessionsModal = appPage.getByTestId("os-sessions-modal");
    await sessionsModal.getByTestId(`os-sessions-modal-session-${session.id}`).first().click();
    await expect(sessionsModal).toHaveCount(0);
    await expect(sessionWindow(appPage, session.id)).toBeVisible();
  }

  const sessionWindowOf = (snapshot: WindowManagerSnapshot, sessionId: string) =>
    Object.values(snapshot.windows).find(
      window => window.app === "session" && window.instance_key === sessionId
    );
  await expect
    .poll(async () => {
      const snapshot = await windowManagerSnapshot(runtime, workspace.id);
      return [sessionWindowOf(snapshot, first.id), sessionWindowOf(snapshot, second.id)].every(
        Boolean
      );
    })
    .toBe(true);
  const snapshot = await windowManagerSnapshot(runtime, workspace.id);
  const firstWindow = sessionWindowOf(snapshot, first.id);
  const secondWindow = sessionWindowOf(snapshot, second.id);
  if (!firstWindow || !secondWindow) throw new Error("both sessions must own a window");
  expect(firstWindow.tab_id).not.toBe(secondWindow.tab_id);
  const order = desktopTabIds(snapshot, firstWindow.desktop_id);
  expect(order.indexOf(secondWindow.tab_id)).toBe(order.indexOf(firstWindow.tab_id) + 1);

  await expect(shell.tab(secondWindow.tab_id)).toHaveAttribute("aria-selected", "true");
  await expect(shell.tab(firstWindow.tab_id)).not.toHaveAttribute("aria-selected", "true");
  await expect(sessionWindow(appPage, first.id)).toBeHidden();
  // The rendered bar follows the authority's order.
  await expect
    .poll(() => shell.tabs.evaluateAll(tabs => tabs.map(tab => tab.getAttribute("data-testid"))))
    .toEqual(order.map(id => `os-tab-${id}`));
});

// Invariant: closing the active tab activates its right neighbour (else the left one), reopen
// restores the tab at its former position with its route, and a middle click closes a tab
// (US-002, US-006). Owner: tab bar + daemon close/reopen; canonical suite: this file.
test("Tabs-split E2E-002: close, reopen, and middle-click keep the bar's order and routes", async ({
  appPage,
  runtime,
}) => {
  const workspace = await prepareShell(appPage, runtime);
  const ids = await openFixtureWindows(runtime, workspace.id, ["loops", "agents", "marketplace"]);
  const shell = osShellSelectors(appPage);
  const opened = await windowManagerSnapshot(runtime, workspace.id);
  const order = desktopTabIds(opened, "desktop-default");
  // Close the fixture tab that has a neighbour on each side.
  const target = ids
    .map(id => ({ id, index: order.indexOf(opened.windows[id]?.tab_id ?? "") }))
    .find(entry => entry.index > 0 && entry.index < order.length - 1);
  if (!target) throw new Error("the close fixture needs a tab between two others");
  const closedTab = order[target.index] ?? "";
  const rightNeighbour = order[target.index + 1] ?? "";
  const routes: Record<string, WindowRoute> = {
    loops: { pathname: "/loops", search: { view: "cards" } },
    agents: { pathname: `/agents/${encodeURIComponent(browserLifecycleAgent)}`, search: {} },
    marketplace: { pathname: "/marketplace", search: { q: "reopen" } },
  };
  const route = routes[opened.windows[target.id]?.app ?? ""];
  if (!route) throw new Error("the close fixture's target must have a known route");
  await executeWindowManagerCommand(runtime, workspace.id, {
    commandId: "window.navigate",
    payload: { window_id: target.id, mode: "replace", route },
  });

  await shell.tab(closedTab).click();
  await expect(shell.window(target.id)).toBeVisible();
  await appPage.keyboard.press("ControlOrMeta+W");
  await expect(shell.tab(closedTab)).toHaveCount(0);
  await expect(shell.tab(rightNeighbour)).toHaveAttribute("aria-selected", "true");

  await appPage.keyboard.press("ControlOrMeta+Shift+T");
  await expect(shell.window(target.id)).toBeVisible();
  await expect
    .poll(async () => {
      const snapshot = await windowManagerSnapshot(runtime, workspace.id);
      const reopened = snapshot.windows[target.id];
      return {
        index: desktopTabIds(snapshot, "desktop-default").indexOf(reopened?.tab_id ?? ""),
        route: reopened?.route,
      };
    })
    .toEqual({ index: target.index, route });
  await expect(shell.tabOfWindow(target.id)).toHaveAttribute("aria-selected", "true");

  // A middle click closes a tab without activating it first.
  await shell.tab(rightNeighbour).click({ button: "middle" });
  await expect(shell.tab(rightNeighbour)).toHaveCount(0);
  await expect(shell.tabOfWindow(target.id)).toHaveAttribute("aria-selected", "true");
});

// Invariant: jump, next, and previous shortcuts activate the expected tab of the active
// desktop, and a jump past the last tab changes nothing (US-003). Owner: tab shortcuts;
// canonical suite: this file.
test("Tabs-split E2E-003: jump and next/previous shortcuts activate the expected tabs", async ({
  appPage,
  runtime,
}) => {
  // `meta` chords follow the platform's primary modifier. On Linux runners that is Control,
  // which `desktop.switch.N` also binds; pin the Mac primary so the tab chords are unambiguous.
  await appPage.addInitScript(() => {
    Object.defineProperty(Navigator.prototype, "platform", { get: () => "MacIntel" });
  });
  await appPage.reload({ waitUntil: "domcontentloaded" });
  const workspace = await prepareShell(appPage, runtime);
  // A fresh desktop has no tabs (#1799), so four windows make four tabs.
  await openFixtureWindows(runtime, workspace.id, ["loops", "agents", "marketplace", "loops"]);
  const shell = osShellSelectors(appPage);
  const order = desktopTabIds(
    await windowManagerSnapshot(runtime, workspace.id),
    "desktop-default"
  );
  expect(order.length).toBeGreaterThanOrEqual(4);
  expect(order.length).toBeLessThan(8);
  const expectActive = async (tabId: string | undefined) => {
    if (!tabId) throw new Error("the shortcut fixture must hold the expected tab");
    await expect(shell.tab(tabId)).toHaveAttribute("aria-selected", "true");
  };
  await expect(shell.tabs).toHaveCount(order.length);

  await appPage.keyboard.press("Meta+Digit1");
  await expectActive(order[0]);
  await appPage.keyboard.press("Meta+Digit3");
  await expectActive(order[2]);
  await appPage.keyboard.press("Control+Tab");
  await expectActive(order[3]);
  await appPage.keyboard.press("Control+Shift+Tab");
  await expectActive(order[2]);
  await appPage.keyboard.press("Control+Shift+Tab");
  await expectActive(order[1]);
  // Jumping past the last tab changes nothing.
  await appPage.keyboard.press("Meta+Digit8");
  await expectActive(order[1]);
  await appPage.keyboard.press("Meta+Digit9");
  await expectActive(order.at(-1));
});

test("E2E-039 (logical E2E-004/013): a crowded tab bar keeps overflow, tooltip, and last-tab reachability", async ({
  appPage,
  runtime,
}) => {
  // Tabs shrink to fit down to the 40px floor before the bar scrolls (spec "Tab width"): at
  // 1280px the strip holds about 26 floor tabs, so 30 windows overflow it.
  await appPage.setViewportSize({ width: 1280, height: 720 });
  const workspace = await prepareShell(appPage, runtime);
  const ids = await openFixtureWindows(
    runtime,
    workspace.id,
    Array.from({ length: 30 }, () => "loops")
  );
  const shell = osShellSelectors(appPage);
  const order = desktopTabIds(
    await windowManagerSnapshot(runtime, workspace.id),
    "desktop-default"
  );
  expect(order.length).toBeGreaterThanOrEqual(30);
  await expect(shell.tabs).toHaveCount(order.length);
  for (const id of ids) await expect(shell.tabOfWindow(id)).toHaveCount(1);
  // The strip scrolls; the bar box around it holds the overflow list's trigger.
  const overflow = shell.tabBar.getByRole("button", { name: `All ${order.length} tabs` });
  await expect(overflow).toBeVisible();
  await expect
    .poll(() => shell.tabStrip.evaluate(strip => strip.scrollWidth > strip.clientWidth))
    .toBe(true);
  await expect(shell.newTab).toBeInViewport({ ratio: 1 });
  const lastID = ids.at(-1);
  if (!lastID) throw new Error("overflow fixture must retain its last tab");
  const lastTab = shell.tabOfWindow(lastID);
  await lastTab.scrollIntoViewIfNeeded();
  await expect(lastTab).toBeVisible();
  await appPage.mouse.move(1, 1);
  await lastTab.hover();
  await expect(appPage.locator('[data-slot="tooltip-content"]')).toContainText("Loops");
  await lastTab.click();
  await expect(lastTab).toHaveAttribute("aria-selected", "true");
  await expect(shell.newTab).toBeInViewport({ ratio: 1 });
  const panel = appPage
    .getByRole("tabpanel", { name: "Loops", exact: true })
    .filter({ has: shell.window(lastID) });
  await expect(panel).toBeVisible();
  const panelId = await panel.getAttribute("id");
  if (!panelId) throw new Error("The active panel has no ID");
  await expect(lastTab).toHaveAttribute("aria-controls", panelId);
  await expect(shell.window(lastID)).toBeVisible();
});

test("E2E-040 (logical E2E-007): Cmd+W closes an attention-bearing session tab and reopens in reverse order", async ({
  appPage,
  runtime,
}) => {
  const workspace = await prepareShell(appPage, runtime);
  const session = await createNamedSessionForAgent(
    runtime,
    workspace.id,
    "Closed-tab survivor",
    "permission-hardening-agent"
  );
  const secondSession = await createNamedSession(runtime, workspace.id, "Closed-tab reverse order");
  const [loopsID] = await openFixtureWindows(runtime, workspace.id, ["loops", "agents"]);
  if (!loopsID) throw new Error("reopen fixture must open a Loops tab");
  const sessionID = await openSessionWindowInAuthority(runtime, workspace.id, session);
  const secondSessionID = await openSessionWindowInAuthority(runtime, workspace.id, secondSession);
  const shell = osShellSelectors(appPage);
  const layoutUnavailable = appPage
    .getByRole("status")
    .filter({ hasText: /Reconnecting…|Can.t save window layout/ });
  await expect(shell.tabOfWindow(sessionID)).toBeVisible();
  await shell.tabOfWindow(sessionID).click();
  const composer = shell.window(sessionID).getByRole("textbox", { name: "Session prompt" });
  await composer.fill("exercise permission hardening");
  await composer.press("Enter");
  await expect(shell.window(sessionID).getByTestId("permission-dock")).toBeVisible();
  await expect(
    appPage.getByRole("button", { name: "Sessions" }).locator('[data-slot="os-dock-badge"]')
  ).toBeVisible();
  await expect(layoutUnavailable).toHaveCount(0);
  await appPage.keyboard.press("ControlOrMeta+W");
  await expect(shell.window(sessionID)).toHaveCount(0);
  await expect(shell.tabOfWindow(sessionID)).toHaveCount(0);
  await expect(
    appPage.getByRole("button", { name: "Sessions" }).locator('[data-slot="os-dock-badge"]')
  ).toBeVisible();
  await shell.tabOfWindow(secondSessionID).click();
  await expect(layoutUnavailable).toHaveCount(0);
  await appPage.keyboard.press("ControlOrMeta+W");
  await expect(shell.window(secondSessionID)).toHaveCount(0);
  await appPage.reload({ waitUntil: "domcontentloaded" });
  await expect(shell.tabOfWindow(loopsID)).toBeVisible();
  await expect(layoutUnavailable).toHaveCount(0);
  await appPage.keyboard.press("ControlOrMeta+Shift+T");
  await expect(shell.window(secondSessionID)).toBeVisible();
  await appPage.keyboard.press("ControlOrMeta+Shift+T");
  await expect(shell.window(sessionID)).toBeVisible();
  await expect(shell.tabOfWindow(sessionID)).toHaveAttribute("aria-selected", "true");
  await expect(
    shell.window(sessionID).getByRole("textbox", { name: "Session prompt" })
  ).toBeVisible();
});

test("E2E-041 (logical E2E-003): Loops root, Loop configure, and session document heads survive tab switches", async ({
  appPage,
  runtime,
}) => {
  const workspace = await prepareShell(appPage, runtime);
  const loopName = "tab-head-identity-loop";
  await createPaletteLoop(runtime, workspace.id, loopName);
  const session = await createNamedSession(runtime, workspace.id, "Draft preservation");
  const [loopsID, loopConfigID] = await openFixtureWindows(runtime, workspace.id, [
    "loops",
    "loops",
  ]);
  if (!loopsID || !loopConfigID) {
    throw new Error("head fixture must open root and Loop configure tabs");
  }
  const sessionID = await openSessionWindowInAuthority(runtime, workspace.id, session);
  const shell = osShellSelectors(appPage);

  await shell.tabOfWindow(loopsID).click();
  await expect(shell.window(loopsID).locator('[data-slot="topbar-title"]')).toContainText("Loops");
  await executeWindowManagerCommand(runtime, workspace.id, {
    commandId: "window.navigate",
    payload: {
      window_id: loopConfigID,
      mode: "push",
      route: {
        pathname: `/loops/${encodeURIComponent(loopName)}/configure`,
        search: {},
      },
    },
  });
  await shell.tabOfWindow(loopConfigID).click();
  await expect(shell.window(loopConfigID).locator('[data-slot="topbar-crumbs"]')).toContainText(
    loopName
  );
  await shell.tabOfWindow(sessionID).click();
  const composer = shell.window(sessionID).getByRole("textbox", { name: "Session prompt" });
  await composer.fill("draft survives a tab switch");

  await expect(shell.window(sessionID).locator('[data-slot="topbar-title"]')).toContainText(
    "Draft preservation"
  );
  await shell.tabOfWindow(loopsID).click();
  await expect(shell.window(loopsID).locator('[data-slot="topbar-title"]')).toContainText("Loops");
  await expect(shell.window(sessionID)).toBeHidden();
  await shell.tabOfWindow(sessionID).click();
  await expect(composer).toHaveText("draft survives a tab switch");
});

test("E2E-042 (logical E2E-009): breadcrumb back pops only the active tab navigation stack", async ({
  appPage,
  runtime,
}) => {
  const workspace = await prepareShell(appPage, runtime);
  const loopName = "tab-local-nav-loop";
  await createPaletteLoop(runtime, workspace.id, loopName);
  const [loopsID, agentsID] = await openFixtureWindows(runtime, workspace.id, ["loops", "agents"]);
  if (!loopsID || !agentsID) throw new Error("navigation fixture must open two tabs");
  const shell = osShellSelectors(appPage);
  await shell.tabOfWindow(loopsID).click();
  await expect(shell.tabOfWindow(loopsID)).toHaveAttribute("aria-selected", "true");
  await executeWindowManagerCommand(runtime, workspace.id, {
    commandId: "window.navigate",
    payload: {
      window_id: loopsID,
      mode: "push",
      route: { pathname: `/loops/${encodeURIComponent(loopName)}`, search: {} },
    },
  });
  await expect(shell.window(loopsID).getByTestId("loop-detail")).toBeVisible();
  await executeWindowManagerCommand(runtime, workspace.id, {
    commandId: "window.navigate",
    payload: {
      window_id: loopsID,
      mode: "push",
      route: {
        pathname: `/loops/${encodeURIComponent(loopName)}/run`,
        search: {},
      },
    },
  });
  await expect
    .poll(async () => (await windowManagerSnapshot(runtime, workspace.id)).windows[loopsID]?.route)
    .toEqual({
      pathname: `/loops/${loopName}/run`,
      search: {},
    });
  const loopsWin = shell.window(loopsID);
  await expect(loopsWin.locator('[data-slot="topbar-crumbs"]')).toContainText(loopName);
  await expect(loopsWin.locator('[data-slot="topbar-title"]')).toContainText("Run");
  await expect(loopsWin.locator('[data-slot="topbar-back"]')).toBeVisible();
  await loopsWin.locator('[data-slot="topbar-back"]').click();
  await expect
    .poll(async () => (await windowManagerSnapshot(runtime, workspace.id)).windows[loopsID]?.route)
    .toEqual({ pathname: `/loops/${loopName}`, search: {} });
  expect((await windowManagerSnapshot(runtime, workspace.id)).windows[agentsID]?.route).toEqual({
    pathname: "/agents",
    search: {},
  });
});
