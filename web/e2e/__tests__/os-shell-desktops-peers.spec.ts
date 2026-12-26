import type { Page } from "@playwright/test";

import {
  appWindow,
  openAppWindow as openDockApp,
  sessionWindow,
  switchWorkspace,
  windowID,
} from "../fixtures/os-navigation";
import {
  type SettingsRestartAction,
  type WindowManagerTab,
  activeDesktop,
  browserClientId,
  currentRoute,
  desktopTabIds,
  executeWindowManagerCommand,
  nodeWindowIds,
  openFixtureWindows,
  openSessionWindowInAuthority,
  osShellRuntimeOptions,
  pollRestartStatus,
  routeWindowManagerStream,
  runWindowManagerCLI,
  splitWindowBeside,
  tabForWindow,
  windowManagerClient,
  windowManagerClientStorageKey,
  windowManagerSnapshot,
} from "../fixtures/os-shell-wm";
import {
  assertDesktopPagerLayout,
  boxCenter,
  createNamedSession,
  createNamedSessionForAgent,
  escapeRegExp,
  movePointer,
  openMenu,
  openPeerPage,
  openSessionsCatalog,
  prepareShell,
  sessionHistoryContains,
  startPointerDrag,
} from "../fixtures/os-shell-helpers";
import {
  restartRetiredKnowledgeWindowRuntime,
  seedLegacyWindowLayout,
  seedRetiredKnowledgeWindow,
} from "../fixtures/retired-knowledge-window";
import { osShellSelectors, sessionWindowSelectors } from "../fixtures/selectors";
import { expect, test } from "../fixtures/test";
import { completeOnboardingIfPrompted } from "../fixtures/workspace";

test.use({ runtimeOptions: osShellRuntimeOptions });

test("E2E-010 and E2E-018: peers converge topology while the active tab stays client-local", async ({
  appPage,
  browser,
  runtime,
}) => {
  const workspace = await prepareShell(appPage, runtime);
  // A real tab each client starts on: a fresh desktop has no tabs (#1799).
  const [agentsID] = await openFixtureWindows(runtime, workspace.id, ["agents"]);
  const second = await openPeerPage(browser, runtime);
  try {
    await expect(osShellSelectors(second).tabOfWindow(agentsID ?? "")).toBeVisible();
    const firstWindow = await openDockApp(appPage, "Loops", "loops");
    const loopsID = await windowID(firstWindow);
    const secondWindow = appWindow(second, "loops");
    // The peer's bar gains the tab without switching to it.
    await expect(osShellSelectors(second).tabOfWindow(loopsID)).toBeVisible();
    await expect(secondWindow).toBeHidden();
    const [firstClientId, secondClientId] = await Promise.all([
      browserClientId(appPage),
      browserClientId(second),
    ]);
    expect(firstClientId).not.toBe(secondClientId);

    const created = await executeWindowManagerCommand(runtime, workspace.id, {
      commandId: "desktop.create",
      payload: { desktop_id: "", name: "Peer target" },
    });
    const targetDesktop = created.snapshot.desktops.find(
      desktop => desktop.id !== "desktop-default"
    );
    if (!targetDesktop) throw new Error("desktop.create must return the created desktop");
    await expect(activeDesktop(appPage, targetDesktop.id)).toBeAttached();
    await expect(activeDesktop(second, targetDesktop.id)).toBeAttached();

    await runWindowManagerCLI(runtime, [
      "desktop",
      "switch",
      "--workspace",
      workspace.id,
      "--revision",
      String(created.snapshot.revision),
      "--client",
      firstClientId,
      "--id",
      targetDesktop.id,
    ]);

    await expect
      .poll(() => windowManagerClient(runtime, workspace.id, firstClientId))
      .toMatchObject({ active_desktop_id: targetDesktop.id });
    await expect
      .poll(() => windowManagerClient(runtime, workspace.id, secondClientId))
      .toMatchObject({ active_desktop_id: "desktop-default" });
    await expect(activeDesktop(appPage, targetDesktop.id)).toHaveAttribute("data-active", "true");
    await expect(activeDesktop(second, "desktop-default")).toHaveAttribute("data-active", "true");
    // The target desktop starts with no tabs (#1799); its first tab is where both clients stand
    // there, so the moved Loops tab arrives inactive for the peer.
    await executeWindowManagerCommand(runtime, workspace.id, {
      commandId: "window.open",
      payload: {
        window: {
          id: "e2e-peer-target-marketplace",
          app: "marketplace",
          route: { pathname: "/marketplace", search: {} },
          desktop_id: targetDesktop.id,
        },
      },
    });
    // Moving the Loops tab converges for every client; which tab each one shows stays its own.
    await executeWindowManagerCommand(runtime, workspace.id, {
      commandId: "window.move",
      payload: {
        window_id: loopsID,
        destination_desktop_id: targetDesktop.id,
        placement: "tab",
        move_group: true,
      },
    });
    await expect
      .poll(async () => (await windowManagerSnapshot(runtime, workspace.id)).windows[loopsID])
      .toMatchObject({ desktop_id: targetDesktop.id });
    const firstShell = osShellSelectors(appPage);
    const peerShell = osShellSelectors(second);
    await expect(firstShell.tabOfWindow(loopsID)).toBeVisible();
    await expect(secondWindow).toBeHidden();
    await second
      .getByRole("button", {
        name: new RegExp(`^Desktop \\d+ of 2: ${escapeRegExp(targetDesktop.name)}$`),
      })
      .click();
    await expect(peerShell.tabOfWindow(loopsID)).toBeVisible();

    await firstShell.tabOfWindow(loopsID).click();
    await expect(firstWindow).toBeVisible();
    await expect(firstShell.tabOfWindow(loopsID)).toHaveAttribute("aria-selected", "true");
    await expect(peerShell.tabOfWindow(loopsID)).not.toHaveAttribute("aria-selected", "true");
    await expect(secondWindow).toBeHidden();
  } finally {
    await second.context().close();
  }
});

test("a copied tab claims its own window-manager identity without rotating the original proof", async ({
  appPage: page,
  runtime,
}) => {
  const workspace = await prepareShell(page, runtime);
  await switchWorkspace(page, workspace.id, workspace.name);
  const initial = await browserClientId(page);
  const registered = (client: string) =>
    windowManagerClient(runtime, workspace.id, client).then(
      () => true,
      () => false
    );
  await expect.poll(() => registered(initial)).toBe(true);
  const duplicate = await page.context().newPage();
  const claims: string[] = [];
  duplicate.on("request", request => {
    if (
      request.method() === "POST" &&
      new URL(request.url()).pathname.endsWith("/window-manager/clients")
    ) {
      claims.push(request.postDataJSON().client_id);
    }
  });
  try {
    await duplicate.addInitScript(({ key, client }) => window.sessionStorage.setItem(key, client), {
      key: windowManagerClientStorageKey,
      client: initial,
    });
    await duplicate.goto(runtime.url("/"), { waitUntil: "domcontentloaded" });
    await completeOnboardingIfPrompted(duplicate);
    await switchWorkspace(duplicate, workspace.id, workspace.name);
    await expect.poll(() => browserClientId(duplicate)).not.toBe(initial);
    const copied = await browserClientId(duplicate);
    await expect.poll(() => registered(copied)).toBe(true);
    expect(claims).toContain(copied);
    expect(claims).not.toContain(initial);
    expect(await browserClientId(page)).toBe(initial);
    const registration = page.waitForRequest(
      request => request.method() === "POST" && new URL(request.url()).pathname.endsWith("/clients")
    );
    await page.reload({ waitUntil: "domcontentloaded" });
    expect((await registration).postDataJSON().client_id).toBe(initial);
    await expect.poll(() => browserClientId(page)).toBe(initial);
  } finally {
    await duplicate.close();
  }
});

// Both tabs must share the browser's connection pool to expose a queued Stop request.
test("RT-013: a shared session takes focus from Marketplace and Stop reaches both browser tabs", async ({
  appPage,
  runtime,
}) => {
  const viewport = { width: 1440, height: 900 };
  await appPage.setViewportSize(viewport);
  const workspace = await prepareShell(appPage, runtime);
  const session = await createNamedSession(runtime, workspace.id, "Shared session");
  const id = encodeURIComponent(session.id);
  const pathname = `/agents/${encodeURIComponent(session.agent_name)}/sessions/${id}`;
  const endpoint = `/api/workspaces/${encodeURIComponent(workspace.id)}/sessions/${id}`;
  const readSession = () => runtime.requestJSON(endpoint);
  const prompt = "reply in secondary window";
  const reply = "Secondary stream completed independently.";

  await appPage.goto(runtime.url(pathname), { waitUntil: "domcontentloaded" });
  const original = sessionWindow(appPage, session.id);
  await expect(original).toBeVisible();
  const host = await windowID(original);
  const expectFocused = async (page: Page) => {
    const win = sessionWindow(page, session.id);
    await expect(win).toBeVisible();
    await expect(win).toHaveAttribute("data-focused", "");
    expect(await windowID(win)).toBe(host);
    await expect(osShellSelectors(page).tabOfWindow(host)).toHaveAttribute("aria-selected", "true");
    await expect.poll(() => currentRoute(page)).toEqual({ pathname, search: {} });
  };
  await expectFocused(appPage);
  const controls = sessionWindowSelectors(original);
  await controls.composerTextarea.fill(prompt);
  await controls.composerTextarea.press("Enter");
  await expect(controls.chatView).toContainText(reply);
  await expect.poll(readSession).toMatchObject({
    session: { state: "active", badge: "idle", attachable: true },
  });

  const peer = await appPage.context().newPage();
  try {
    await peer.setViewportSize(viewport);
    await peer.goto(runtime.url("/"), { waitUntil: "domcontentloaded" });
    await prepareShell(peer, runtime);
    const marketplace = await openDockApp(peer, "Marketplace", "marketplace");
    await peer.goto(runtime.url(pathname), { waitUntil: "domcontentloaded" });
    await expectFocused(peer);
    await expect(marketplace).toBeHidden();
    expect(await browserClientId(peer)).not.toBe(await browserClientId(appPage));
    const shared = sessionWindow(peer, session.id);
    const peerControls = sessionWindowSelectors(shared);
    await expect(peerControls.chatView).toContainText(reply);

    await openDockApp(peer, "Marketplace", "marketplace");
    await expect(shared).toBeAttached();
    await expect(shared).toBeHidden();
    await expectFocused(appPage);
    await openSessionsCatalog(peer);
    const catalog = peer.getByTestId("os-sessions-modal");
    await catalog.getByTestId(`os-sessions-modal-session-${session.id}`).first().click();
    await expect(catalog).toHaveCount(0);
    await expectFocused(peer);
    await expect(marketplace).toBeHidden();
    await peerControls.expectStopAvailable(true);

    await appPage.bringToFront();
    await expectFocused(appPage);
    const stop = appPage.waitForResponse(
      response =>
        response.request().method() === "POST" &&
        new URL(response.url()).pathname === `${endpoint}/stop`
    );
    await controls.stopSession();
    expect((await stop).status()).toBe(202);
    await expect.poll(readSession).toMatchObject({
      session: { state: "stopped", stop_reason: "user_canceled", attachable: false },
    });
    await expect(original.getByTestId("session-status-meta")).toContainText(
      "Session status: Stopped"
    );
    const expectStoppedPeer = async () => {
      await expectFocused(peer);
      await expect(shared.getByTestId("session-status-meta")).toContainText(
        "Session status: Stopped"
      );
      await expect(peerControls.chatView).toContainText(prompt);
      await expect(peerControls.chatView).toContainText(reply);
      await peerControls.expectStopAvailable(false);
    };
    // Hidden documents pause window streams. The peer must catch up on activation, before reload.
    await peer.bringToFront();
    await expectStoppedPeer();
    await peer.reload({ waitUntil: "domcontentloaded" });
    await expectStoppedPeer();
    await expect
      .poll(() => sessionHistoryContains(runtime, workspace.id, session.id, reply))
      .toBe(true);
  } finally {
    await peer.close();
  }
});

test("E2E-012: blocked window-manager stream degrades without blocking work and recovers", async ({
  appPage,
  runtime,
}) => {
  await prepareShell(appPage, runtime);
  const degradedPage = await appPage.context().newPage();
  const stream = await routeWindowManagerStream(degradedPage, true);
  await degradedPage.goto(runtime.url("/"), { waitUntil: "domcontentloaded" });
  await completeOnboardingIfPrompted(degradedPage);

  const degradedStatus = degradedPage
    .getByRole("status")
    .filter({ hasText: /Reconnecting…|Can.t save window layout/ });
  await expect(degradedStatus).toBeVisible();
  // Commands travel over HTTP, so opening a tab still works while the stream is down.
  const loops = await openDockApp(degradedPage, "Loops", "loops");
  const loopsID = await windowID(loops);
  await expect(osShellSelectors(degradedPage).tabOfWindow(loopsID)).toBeVisible();

  stream.unblock();
  await expect(degradedStatus).toHaveCount(0);
  await degradedPage.reload({ waitUntil: "domcontentloaded" });
  await expect(appWindow(degradedPage, "loops")).toBeVisible();
  await expect(osShellSelectors(degradedPage).tabOfWindow(loopsID)).toHaveAttribute(
    "aria-selected",
    "true"
  );
});

test("E2E-009: the pager and overview keep desktop arrangements independent", async ({
  appPage,
  runtime,
}) => {
  const workspace = await prepareShell(appPage, runtime);
  const loops = await openDockApp(appPage, "Loops", "loops");
  const loopsID = await windowID(loops);
  const loopsTab = (await windowManagerSnapshot(runtime, workspace.id)).windows[loopsID]?.tab_id;
  if (!loopsTab) throw new Error("Loops must sit in an authoritative tab");

  for (let index = 2; index <= 8; index += 1) {
    await executeWindowManagerCommand(runtime, workspace.id, {
      commandId: "desktop.create",
      payload: { desktop_id: `desktop-e2e-${index}`, name: `Desktop ${index}` },
    });
  }

  const pager = appPage.getByRole("navigation", { name: "Desktops" });
  await expect(pager).toBeVisible();
  await expect(pager.getByRole("button", { name: "Desktop 1 of 8: Desktop 1" })).toHaveAttribute(
    "aria-current",
    "page"
  );
  await expect(pager.getByRole("button", { name: "Show 3 later desktops" })).toBeVisible();
  await assertDesktopPagerLayout(appPage);

  await pager.getByRole("button", { name: "Desktop 2 of 8: Desktop 2" }).click();
  await expect(activeDesktop(appPage, "desktop-e2e-2")).toHaveAttribute("data-active", "true");
  await expect(loops).toBeHidden();
  // A fresh desktop has no tabs and shows the empty-desktop prompt (#1799). Every desktop stays
  // mounted behind `inert`, so scope to the desktop the pager just activated.
  const desktopTwo = activeDesktop(appPage, "desktop-e2e-2");
  await expect(desktopTwo.locator('[data-app="new-tab"]')).toHaveCount(0);
  await expect(desktopTwo.getByTestId("os-desk-empty")).toBeVisible();
  const vault = await openDockApp(appPage, "Vault", "vault");
  const vaultID = await windowID(vault);
  await expect(vault).toBeVisible();
  await expect
    .poll(async () => (await windowManagerSnapshot(runtime, workspace.id)).windows[vaultID])
    .toMatchObject({ desktop_id: "desktop-e2e-2" });

  await pager.getByRole("button", { name: "Show 3 later desktops" }).click();
  const overview = appPage.locator('[data-slot="desktops-overview"]');
  await expect(overview).toBeVisible();
  await expect(overview.getByRole("button", { name: "Switch to Desktop 6" })).toBeFocused();
  await expect(overview.getByRole("button", { name: "Current desktop Desktop 2" })).toBeVisible();
  // Each card lists exactly the tabs on its desktop.
  const vaultTab = (await windowManagerSnapshot(runtime, workspace.id)).windows[vaultID]?.tab_id;
  if (!vaultTab) throw new Error("Vault must sit in an authoritative tab");
  for (const [desktop, present, absent] of [
    ["Desktop 1", loopsTab, vaultTab],
    ["Desktop 2", vaultTab, loopsTab],
  ] as const) {
    const card = overview.getByRole("listitem", { name: desktop, exact: true });
    await expect(card.locator(`[data-tab-id="${present}"]`)).toBeVisible();
    await expect(card.locator(`[data-tab-id="${absent}"]`)).toHaveCount(0);
  }
  await expect(overview).toBeVisible();
  await overview.getByRole("button", { name: "Switch to Desktop 1" }).click();

  const loopsBack = appWindow(appPage, "loops");
  await expect(loopsBack).toBeVisible();
  await expect(vault).toBeHidden();
  await expect(activeDesktop(appPage, "desktop-default")).toHaveAttribute("data-active", "true");
  expect((await windowManagerSnapshot(runtime, workspace.id)).windows[loopsID]).toMatchObject({
    desktop_id: "desktop-default",
    tab_id: loopsTab,
  });
});

// Invariant: the active tab is per client: switching tabs in one client leaves another's
// unchanged, and a tab opened in one appears in the other's bar without activating there
// (US-024). Owner: per-client tab activation; canonical suite: this file.
test("Tabs-split E2E-014 / E2E-037: two clients keep independent active tabs and share the bar", async ({
  appPage,
  browser,
  runtime,
}) => {
  const workspace = await prepareShell(appPage, runtime);
  const [loopsID, agentsID] = await openFixtureWindows(runtime, workspace.id, ["loops", "agents"]);
  if (!loopsID || !agentsID) throw new Error("client-independence fixture must open two tabs");
  const peer = await openPeerPage(browser, runtime);
  try {
    const shell = osShellSelectors(appPage);
    const peerShell = osShellSelectors(peer);
    const [firstClientID, secondClientID] = await Promise.all([
      browserClientId(appPage),
      browserClientId(peer),
    ]);
    const snapshot = await windowManagerSnapshot(runtime, workspace.id);
    const loopsTab = snapshot.windows[loopsID]?.tab_id ?? "";
    const agentsTab = snapshot.windows[agentsID]?.tab_id ?? "";

    await shell.tab(loopsTab).click();
    await peerShell.tab(agentsTab).click();
    await expect(shell.window(loopsID)).toBeVisible();
    await expect(peerShell.window(agentsID)).toBeVisible();
    await expect
      .poll(
        async () =>
          (await windowManagerClient(runtime, workspace.id, firstClientID)).active_tab?.[
            "desktop-default"
          ]
      )
      .toBe(loopsTab);
    await expect
      .poll(
        async () =>
          (await windowManagerClient(runtime, workspace.id, secondClientID)).active_tab?.[
            "desktop-default"
          ]
      )
      .toBe(agentsTab);

    // Switching tabs in one client leaves the other where it was.
    await shell.tab(agentsTab).click();
    await expect(shell.window(agentsID)).toBeVisible();
    await expect(peerShell.tab(agentsTab)).toHaveAttribute("aria-selected", "true");
    await peerShell.tab(loopsTab).click();
    await expect(peerShell.window(loopsID)).toBeVisible();
    await expect(shell.tab(agentsTab)).toHaveAttribute("aria-selected", "true");
    await expect(shell.window(loopsID)).toBeHidden();

    // A tab opened in one client appears in the other's bar without taking over its view.
    const marketplace = await openDockApp(appPage, "Marketplace", "marketplace");
    const marketplaceID = await windowID(marketplace);
    await expect(peerShell.tabOfWindow(marketplaceID)).toBeVisible();
    await expect(peerShell.tabOfWindow(marketplaceID)).not.toHaveAttribute("aria-selected", "true");
    await expect(peerShell.tab(loopsTab)).toHaveAttribute("aria-selected", "true");
    await expect(peer.getByTestId(`os-window-${marketplaceID}`)).toBeHidden();
  } finally {
    await peer.context().close();
  }
});

// Invariant: a tab dragged onto a top-bar desktop indicator moves to that desktop and each bar
// reflects it; the overview lists every desktop's tabs; a tab row dragged onto another card moves
// the whole tab there; choosing a tab switches to its desktop, activates it and closes the
// overview; a card dragged onto another reorders desktops; Escape closes and leaves the desktop
// as it was; closing a desktop with tabs asks for a destination and moves them, closing none
// (US-014, US-015, US-016). Owner: desktop indicators + desktops overview + tab drag store
// `desktop` target + desktop commands; canonical suite: this file.
test("Tabs-split E2E-011: a tab dragged onto a desktop indicator moves there; the overview lists tabs per desktop, moves a dragged tab, jumps, reorders and closes into a destination", async ({
  appPage,
  runtime,
}) => {
  await appPage.setViewportSize({ width: 1440, height: 900 });
  const workspace = await prepareShell(appPage, runtime);
  const [loopsID, agentsID] = await openFixtureWindows(runtime, workspace.id, ["loops", "agents"]);
  if (!loopsID || !agentsID) throw new Error("the overview fixture needs two windows");
  const second = "desktop-e2e-second";
  await executeWindowManagerCommand(runtime, workspace.id, {
    commandId: "desktop.create",
    payload: { desktop_id: second, name: "Second" },
  });
  const shell = osShellSelectors(appPage);
  const snapshot = await windowManagerSnapshot(runtime, workspace.id);
  const agentsTab = tabForWindow(snapshot, agentsID)?.id;
  if (!agentsTab) throw new Error("Agents must sit in an authoritative tab");
  const firstTabs = desktopTabIds(snapshot, "desktop-default");

  const loopsTab = tabForWindow(snapshot, loopsID)?.id;
  if (!loopsTab) throw new Error("Loops must sit in an authoritative tab");
  const indicators = appPage.getByRole("navigation", { name: "Desktops" });
  const dragTabOntoIndicator = async (tabId: string, desktopName: string) => {
    await startPointerDrag(appPage, await boxCenter(shell.tab(tabId)));
    // During the drag every indicator grows into a labelled drop target.
    const target = indicators.getByRole("button", { name: `Move tab to ${desktopName}` });
    await movePointer(appPage, await boxCenter(target));
    await expect(target).toHaveAttribute("data-drop-target", "true");
    await appPage.mouse.up();
  };

  await test.step("a tab dragged onto a top-bar indicator moves there and each bar shows it", async () => {
    await dragTabOntoIndicator(loopsTab, "Second");
    await expect
      .poll(async () => (await windowManagerSnapshot(runtime, workspace.id)).windows[loopsID])
      .toMatchObject({ desktop_id: second, tab_id: loopsTab });
    await expect(shell.tab(loopsTab)).toHaveCount(0);
    await indicators.getByRole("button", { name: "Desktop 2 of 2: Second" }).click();
    await expect(activeDesktop(appPage, second)).toHaveAttribute("data-active", "true");
    await expect(shell.tab(loopsTab)).toBeVisible();

    // And back, so the overview steps start from the fixture's own tabs.
    await dragTabOntoIndicator(loopsTab, "Desktop 1");
    await expect
      .poll(async () => (await windowManagerSnapshot(runtime, workspace.id)).windows[loopsID])
      .toMatchObject({ desktop_id: "desktop-default", tab_id: loopsTab });
    await expect(shell.tab(loopsTab)).toHaveCount(0);
    await indicators.getByRole("button", { name: "Desktop 1 of 2: Desktop 1" }).click();
    await expect(activeDesktop(appPage, "desktop-default")).toHaveAttribute("data-active", "true");
    await expect(shell.tab(loopsTab)).toBeVisible();
  });

  const overview = appPage.locator('[data-slot="desktops-overview"]');
  const openOverview = async () => {
    await openMenu(appPage, "Window");
    await appPage.getByRole("menuitem", { name: /^All desktops/ }).click();
    await expect(overview).toBeVisible();
  };
  const card = (name: string) => overview.getByRole("listitem", { name, exact: true });
  const tabRow = (tabId: string) =>
    overview.locator(`[data-slot="desktop-overview-tab"][data-tab-id="${tabId}"]`);

  await test.step("the overview opens as an overlay listing each desktop's tabs", async () => {
    await openOverview();
    await expect(card("Desktop 1").locator('[data-slot="desktop-overview-tab"]')).toHaveCount(
      Math.min(firstTabs.length, 4)
    );
    // A new desktop starts with no tabs, and the Loops tab moved back out of it (#1799).
    await expect(card("Second").locator('[data-slot="desktop-overview-tab"]')).toHaveCount(0);
    await expect(card("Second").getByText("0 tabs", { exact: true })).toBeVisible();
  });

  await test.step("a tab row dragged onto another card moves the tab there", async () => {
    await startPointerDrag(appPage, await boxCenter(tabRow(agentsTab)));
    await movePointer(appPage, await boxCenter(card("Second")));
    await expect(card("Second")).toHaveAttribute("data-drop-target", "true");
    await appPage.mouse.up();
    await expect
      .poll(async () => (await windowManagerSnapshot(runtime, workspace.id)).windows[agentsID])
      .toMatchObject({ desktop_id: second, tab_id: agentsTab });
    await expect(card("Second").locator(`[data-tab-id="${agentsTab}"]`)).toBeVisible();
    await expect(card("Desktop 1").locator(`[data-tab-id="${agentsTab}"]`)).toHaveCount(0);
    await expect(overview).toBeVisible();
  });

  await test.step("choosing a tab jumps to it and closes the overview", async () => {
    await tabRow(agentsTab).click();
    await expect(overview).toBeHidden();
    await expect(activeDesktop(appPage, second)).toHaveAttribute("data-active", "true");
    await expect(shell.tab(agentsTab)).toHaveAttribute("aria-selected", "true");
    await expect(shell.window(agentsID)).toBeVisible();
  });

  await test.step("dragging a card reorders desktops", async () => {
    await openOverview();
    const thumbnail = card("Second").getByRole("button", { name: "Current desktop Second" });
    await startPointerDrag(appPage, await boxCenter(thumbnail));
    await movePointer(appPage, await boxCenter(card("Desktop 1")));
    await expect(overview.locator('[data-slot="desktop-gap"]')).toHaveCount(1);
    await appPage.mouse.up();
    await expect
      .poll(async () =>
        [...(await windowManagerSnapshot(runtime, workspace.id)).desktops]
          .sort((left, right) => left.order - right.order)
          .map(desktop => desktop.id)
      )
      .toEqual([second, "desktop-default"]);
    // The release was a drop, not a click: the overview stays open on the same desktop.
    await expect(overview).toBeVisible();
  });

  await test.step("Escape closes the overview and leaves the desktop as it was", async () => {
    await appPage.keyboard.press("Escape");
    await expect(overview).toBeHidden();
    await expect(activeDesktop(appPage, second)).toHaveAttribute("data-active", "true");
    await expect(shell.tab(agentsTab)).toHaveAttribute("aria-selected", "true");
  });

  await test.step("closing a desktop with tabs asks for a destination and moves them", async () => {
    const before = await windowManagerSnapshot(runtime, workspace.id);
    // A tab holding only a New Tab window is a placeholder, not content: the delete drops it
    // (spec "Empty desktop"; reducer UT-039) and moves every other tab.
    const secondTabs = before.desktops.find(desktop => desktop.id === second)?.tabs ?? [];
    const isPlaceholder = (tab: WindowManagerTab) => {
      const ids = nodeWindowIds(tab.root);
      return ids.length === 1 && before.windows[ids[0] ?? ""]?.app === "new-tab";
    };
    const moving = secondTabs.filter(tab => !isPlaceholder(tab)).map(tab => tab.id);
    const dropped = secondTabs.filter(isPlaceholder).flatMap(tab => nodeWindowIds(tab.root));
    expect(moving).toContain(agentsTab);
    await openOverview();
    const closing = card("Second");
    await closing.getByRole("button", { name: "Close Second" }).click();
    const confirm = closing.getByRole("button", { name: "Confirm: Close Second" });
    await expect(confirm).toBeDisabled();
    await closing.getByRole("combobox").selectOption({ label: "Desktop 1" });
    await confirm.click();
    await expect
      .poll(async () =>
        (await windowManagerSnapshot(runtime, workspace.id)).desktops.map(desktop => desktop.id)
      )
      .toEqual(["desktop-default"]);
    const after = await windowManagerSnapshot(runtime, workspace.id);
    // Nothing closed: every tab of the closed desktop now ends the destination's bar.
    expect(desktopTabIds(after, "desktop-default").slice(-moving.length)).toEqual(moving);
    expect(after.windows[agentsID]).toMatchObject({ desktop_id: "desktop-default" });
    for (const id of dropped) expect(after.windows[id]).toBeUndefined();
    await expect(card("Desktop 1").getByRole("button", { name: "Close Desktop 1" })).toHaveCount(0);
  });
});

// Invariant: a stored v5 layout opens as tabs: floating and minimized windows become their own
// tabs, a side-by-side snapped pair one split tab and a split stays a split; the success is told
// in the bell (an item counting what moved, toasted once), never inline, and reading it in one
// client clears it in every client and after a reload (US-017). The failure variants stay inline
// and are owned by the notice suite. Owner: v5 converter + migration status + bell; canonical
// suite: this file.
test("Tabs-split E2E-012: a v5 layout opens as tabs and the bell's upgrade item is read for every client", async ({
  appPage,
  browser,
  runtime,
}) => {
  const workspace = await prepareShell(appPage, runtime);
  // A fresh desktop has no tabs (#1799): the first fixture window is the snapped-left one.
  const [, floatingID, snappedID, minimizedID, splitLeadID, splitMemberID] =
    await openFixtureWindows(runtime, workspace.id, [
      "marketplace",
      "loops",
      "agents",
      "marketplace",
      "agents",
      "loops",
    ]);
  if (!floatingID || !snappedID || !minimizedID || !splitLeadID || !splitMemberID) {
    throw new Error("v5 fixture needs five windows");
  }
  // The split lives on its own desktop: a snapped pair only joins when it is the desktop's sole
  // tiled content.
  const created = await executeWindowManagerCommand(runtime, workspace.id, {
    commandId: "desktop.create",
    payload: { desktop_id: "", name: "Split desk" },
  });
  const splitDesk = created.snapshot.desktops.find(desktop => desktop.id !== "desktop-default");
  if (!splitDesk) throw new Error("fixture must create a second desktop");
  for (const id of [splitLeadID, splitMemberID]) {
    await executeWindowManagerCommand(runtime, workspace.id, {
      commandId: "window.move",
      payload: {
        window_id: id,
        destination_desktop_id: splitDesk.id,
        placement: "tab",
        move_group: false,
      },
    });
  }
  await splitWindowBeside(runtime, workspace.id, splitMemberID, splitLeadID, "right");
  const opened = await windowManagerSnapshot(runtime, workspace.id);
  const fixtureIDs = [floatingID, snappedID, minimizedID];
  const others = Object.values(opened.windows)
    .filter(window => window.desktop_id === "desktop-default" && !fixtureIDs.includes(window.id))
    .map(window => window.id);
  const [snappedLeftID, ...floatingOthers] = others;
  if (!snappedLeftID) throw new Error("the default desktop keeps its first fixture window");
  const floating = [floatingID, ...floatingOthers];

  await appPage.goto("about:blank");
  const seeded = await seedLegacyWindowLayout(runtime, {
    workspaceId: workspace.id,
    floating,
    minimized: [minimizedID],
    snapped: [snappedLeftID, snappedID],
    pinned: [snappedID],
  });
  expect(seeded.version).toBe(5);
  expect(seeded.windows[floatingID]?.placement).toBe("floating");
  await restartRetiredKnowledgeWindowRuntime(runtime);
  // The shell can replace the document while it restores the active tab. Keep the record
  // in this tab across navigation so a lost first toast and a duplicate both fail the test.
  const toastLog = "e2e.layout-upgrade-toasts";
  await appPage.addInitScript(key => {
    if (window.top !== window) return;
    const seen = new Map<Element, number>();
    const toasts: string[] = JSON.parse(sessionStorage.getItem(key) ?? "[]");
    const capture = () => {
      for (const element of document.querySelectorAll(
        '[data-testid="os-attention-toast-layout-upgrade"]'
      )) {
        const text = element.textContent ?? "";
        const existing = seen.get(element);
        if (existing === undefined) {
          seen.set(element, toasts.length);
          toasts.push(text);
        } else if (toasts[existing] !== text) {
          toasts[existing] = text;
        } else {
          continue;
        }
        sessionStorage.setItem(key, JSON.stringify(toasts));
      }
    };
    new MutationObserver(capture).observe(document, {
      childList: true,
      subtree: true,
      characterData: true,
    });
    capture();
  }, toastLog);
  await appPage.goto(runtime.url("/"), { waitUntil: "domcontentloaded" });
  await prepareShell(appPage, runtime);

  const loaded = await windowManagerSnapshot(runtime, workspace.id);
  expect(loaded.version).toBe(6);
  const arrangement = (windowId: string) => {
    const tab = tabForWindow(loaded, windowId);
    return tab?.root.kind === "split"
      ? { axis: tab.root.axis, members: nodeWindowIds(tab.root), pinned: tab.pinned }
      : { members: tab ? nodeWindowIds(tab.root) : [], pinned: tab?.pinned };
  };
  expect(arrangement(snappedID)).toEqual({
    axis: "horizontal",
    members: [snappedLeftID, snappedID],
    pinned: false,
  });
  expect(arrangement(splitLeadID)).toMatchObject({ members: [splitLeadID, splitMemberID] });
  for (const id of [...floating, minimizedID]) {
    expect(arrangement(id)).toEqual({ members: [id], pinned: false });
  }

  const description = `Windows converted to tabs · ${floating.length} floating, 1 minimized. Removed pins in splits · 1.`;
  const bellTrigger = '[data-slot="os-menubar-bell"]';
  const upgradeRow = `os-attention-layout-upgrade-${workspace.id}`;
  const notice = appPage.locator('[data-slot="os-upgrade-notice"]');
  const readObservedToasts = () =>
    appPage.evaluate((key): string[] => JSON.parse(sessionStorage.getItem(key) ?? "[]"), toastLog);
  await expect
    .poll(async () => {
      const toasts = await readObservedToasts();
      return toasts.some(
        text => text.includes("Your windows are now tabs") && text.includes(description)
      );
    })
    .toBe(true);
  expect(await readObservedToasts()).toHaveLength(1);
  await expect(notice).toHaveCount(0);

  // Told once per client: a reload that lists the still-unread item again raises no second toast.
  const refreshed = appPage.waitForResponse(
    response => new URL(response.url()).pathname === "/api/notifications/attention" && response.ok()
  );
  await appPage.reload({ waitUntil: "domcontentloaded" });
  await refreshed;
  await expect(osShellSelectors(appPage).tabs.first()).toBeVisible();
  // Keep observing the full post-reload interval, even if the toast disappears early.
  await appPage.evaluate(() => new Promise<void>(resolve => setTimeout(resolve, 1_000)));
  expect(await readObservedToasts()).toHaveLength(1);

  const peer = await openPeerPage(browser, runtime);
  try {
    await peer.locator(bellTrigger).click();
    const peerRow = peer.getByTestId(upgradeRow);
    await expect(peerRow).toContainText("Your windows are now tabs");
    await expect(peerRow).toContainText(description);
    await expect(peer.locator('[data-slot="os-upgrade-notice"]')).toHaveCount(0);

    await appPage.locator(bellTrigger).click();
    const row = appPage.getByTestId(upgradeRow);
    await expect(row).toContainText(description);
    await row.click();
    // Reading it acknowledges the move daemon-side; the bell stays open on what is left.
    await expect(row).toHaveCount(0);
    await expect(appPage.getByTestId("os-bell-popover")).toBeVisible();
    // The peer's open bell drops the item on its next read of the list.
    await expect(peerRow).toHaveCount(0, { timeout: 15_000 });
  } finally {
    await peer.context().close();
  }
  await appPage.reload({ waitUntil: "domcontentloaded" });
  await expect(osShellSelectors(appPage).tabs.first()).toBeVisible();
  await appPage.locator(bellTrigger).click();
  await expect(appPage.getByTestId("os-bell-popover")).toBeVisible();
  await expect(appPage.getByTestId(upgradeRow)).toHaveCount(0);
  await expect(notice).toHaveCount(0);
});

test("E2E-043 (logical E2E-011): CLI close removes an attention tab without losing its session", async ({
  appPage,
  runtime,
}) => {
  const workspace = await prepareShell(appPage, runtime);
  await switchWorkspace(appPage, workspace.id, workspace.name);
  await expect(appPage.getByRole("button", { name: /^Desktop 1 of 1:/ })).toBeEnabled();
  const session = await createNamedSessionForAgent(
    runtime,
    workspace.id,
    "CLI managed attention",
    "permission-hardening-agent"
  );
  await openFixtureWindows(runtime, workspace.id, ["loops"]);
  const sessionID = await openSessionWindowInAuthority(runtime, workspace.id, session);
  const shell = osShellSelectors(appPage);
  const sessionWindow = shell.window(sessionID);
  const sessionTab = shell.tabOfWindow(sessionID);
  await sessionTab.click();
  const composer = sessionWindow.getByRole("textbox", { name: "Session prompt" });
  await composer.fill("exercise permission hardening");
  await composer.press("Enter");
  await expect(sessionWindow.getByTestId("permission-dock")).toBeVisible();
  await expect(sessionTab.getByRole("img", { name: "Session needs input" })).toBeVisible();

  const snapshot = await windowManagerSnapshot(runtime, workspace.id);
  await runWindowManagerCLI(runtime, [
    "window",
    "close",
    "--workspace",
    workspace.id,
    "--revision",
    String(snapshot.revision),
    "--id",
    sessionID,
  ]);
  await expect(sessionWindow).toHaveCount(0);
  await expect(sessionTab).toHaveCount(0);
  await openSessionsCatalog(appPage);
  const sessionsModal = appPage.getByTestId("os-sessions-modal");
  const sessionRow = sessionsModal.getByTestId(`os-sessions-modal-session-${session.id}`).first();
  await expect(sessionRow).toBeVisible();
  await sessionRow.click();
  const restored = appPage.locator('[data-testid^="os-window-"][data-app="session"]:visible');
  await expect(restored).toHaveCount(1);
  await expect(restored.getByTestId("permission-dock")).toBeVisible();
  await restored.getByTestId("permission-reject-menu-trigger").click();
  await appPage.getByTestId("permission-reject-always").click();
  await expect(restored.getByTestId("permission-dock")).toBeHidden();
  await expect(
    appPage.getByRole("button", { name: "Sessions" }).locator('[data-slot="os-dock-badge"]')
  ).toHaveCount(0);
});

test("E2E-044 (logical E2E-015): daemon restart preserves tab order, pin, navigation, and the active tab", async ({
  appPage,
  runtime,
}) => {
  const workspace = await prepareShell(appPage, runtime);
  const [loopsID, agentsID] = await openFixtureWindows(runtime, workspace.id, ["loops", "agents"]);
  if (!loopsID || !agentsID) throw new Error("restart fixture must open two tabs");
  await executeWindowManagerCommand(runtime, workspace.id, {
    commandId: "window.pin",
    payload: { window_id: loopsID, pinned: true },
  });
  await executeWindowManagerCommand(runtime, workspace.id, {
    commandId: "window.navigate",
    payload: {
      window_id: loopsID,
      mode: "push",
      route: { pathname: "/loops/example-loop", search: {} },
    },
  });
  const shell = osShellSelectors(appPage);
  const clientID = await browserClientId(appPage);
  await shell.tabOfWindow(agentsID).click();
  await expect(shell.tabOfWindow(agentsID)).toHaveAttribute("aria-selected", "true");
  const before = await windowManagerSnapshot(runtime, workspace.id);
  const agentsTab = before.windows[agentsID]?.tab_id ?? "";
  const loopsTab = before.windows[loopsID]?.tab_id ?? "";
  await expect
    .poll(
      async () =>
        (await windowManagerClient(runtime, workspace.id, clientID)).active_tab?.["desktop-default"]
    )
    .toBe(agentsTab);
  const beforeOrder = desktopTabIds(before, "desktop-default");

  const restart = await runtime.requestJSON<SettingsRestartAction>(
    "/api/settings/actions/restart",
    {
      method: "POST",
      body: "{}",
    }
  );
  await expect
    .poll(() => pollRestartStatus(runtime, restart.status_url), { timeout: 45_000 })
    .toBe("ready");
  await appPage.reload({ waitUntil: "domcontentloaded" });

  const after = await windowManagerSnapshot(runtime, workspace.id);
  expect(after.version).toBe(6);
  expect(desktopTabIds(after, "desktop-default")).toEqual(beforeOrder);
  expect(tabForWindow(after, loopsID)).toMatchObject({ id: loopsTab, pinned: true });
  expect(after.windows[loopsID]?.nav_stack).toEqual([{ pathname: "/loops", search: {} }]);
  await expect(shell.tab(loopsTab)).toHaveAttribute("data-pinned", /.*/);
  await expect(shell.tab(agentsTab)).toHaveAttribute("aria-selected", "true");
  await expect(shell.window(agentsID)).toBeVisible();
  await expect
    .poll(
      async () =>
        (await windowManagerClient(runtime, workspace.id, clientID)).active_tab?.["desktop-default"]
    )
    .toBe(agentsTab);
});

test("Memory removal E2E-008: a saved layout holding a retired knowledge window opens with its session window and stays stable on reload", async ({
  appPage,
  runtime,
}) => {
  const workspace = await prepareShell(appPage, runtime);
  const session = await createNamedSession(runtime, workspace.id, "Layout upgrade session");
  const sessionWindowID = await openSessionWindowInAuthority(runtime, workspace.id, session);
  // The client-state store is exclusively locked by the daemon. Seed the previous
  // release's raw layout (version 5, a floating knowledge window) during a cold
  // restart, without a reconciling API read.
  await appPage.goto("about:blank");
  const knowledgeID = `${sessionWindowID}-retired-knowledge`;
  const seeded = await seedRetiredKnowledgeWindow(runtime, {
    workspaceId: workspace.id,
    sessionWindowId: sessionWindowID,
    knowledgeWindowId: knowledgeID,
  });
  expect(seeded.version).toBe(5);
  expect(seeded.windows[knowledgeID]?.app).toBe("knowledge");
  expect(seeded.windows[knowledgeID]?.placement).toBe("floating");
  expect(seeded.windows[sessionWindowID]?.app).toBe("session");
  const sessionDesktopID = seeded.windows[sessionWindowID]?.desktop_id;
  const sessionRoute = seeded.windows[sessionWindowID]?.route;
  expect(seeded.windows[knowledgeID]?.desktop_id).toBe(sessionDesktopID);
  expect(seeded.desktops.find(desktop => desktop.id === sessionDesktopID)?.floating).toContain(
    knowledgeID
  );

  // Only boot the daemon after inspecting the actual stored legacy shape. A fresh
  // page then observes the upgraded tab layout and its console output.
  await restartRetiredKnowledgeWindowRuntime(runtime);
  const consoleErrors: string[] = [];
  appPage.on("console", message => {
    if (message.type() === "error") consoleErrors.push(message.text());
  });
  appPage.on("pageerror", error => {
    consoleErrors.push(error.message);
  });
  await appPage.goto(runtime.url("/"), { waitUntil: "domcontentloaded" });

  const loaded = await windowManagerSnapshot(runtime, workspace.id);
  expect(loaded.version).toBe(6);
  expect(loaded.windows[knowledgeID]).toBeUndefined();
  expect(
    loaded.desktops.flatMap(desktop => desktop.tabs.flatMap(tab => nodeWindowIds(tab.root)))
  ).not.toContain(knowledgeID);
  expect(loaded.windows[sessionWindowID]).toMatchObject({
    app: "session",
    desktop_id: sessionDesktopID,
    route: sessionRoute,
  });
  const sessionTab = tabForWindow(loaded, sessionWindowID);
  if (!sessionTab) throw new Error("the upgraded session window must sit in a tab");
  expect(loaded.windows[sessionWindowID]?.tab_id).toBe(sessionTab.id);
  expect(desktopTabIds(loaded, sessionDesktopID ?? "")).toContain(sessionTab.id);
  const shell = osShellSelectors(appPage);
  await expect(shell.tab(sessionTab.id)).toBeVisible();
  await shell.tab(sessionTab.id).click();
  const restoredSession = sessionWindow(appPage, session.id);
  await expect(restoredSession).toBeVisible();

  await appPage.reload({ waitUntil: "domcontentloaded" });
  await expect(shell.tab(sessionTab.id)).toHaveAttribute("aria-selected", "true");
  await expect(restoredSession).toBeVisible();
  const reloaded = await windowManagerSnapshot(runtime, workspace.id);
  expect(reloaded.windows[knowledgeID]).toBeUndefined();
  expect(reloaded.windows[sessionWindowID]?.tab_id).toBe(sessionTab.id);
  expect(desktopTabIds(reloaded, sessionDesktopID ?? "")).toEqual(
    desktopTabIds(loaded, sessionDesktopID ?? "")
  );
  expect(consoleErrors).toEqual([]);
});
