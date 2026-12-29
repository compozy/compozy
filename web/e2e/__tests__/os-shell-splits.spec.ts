import type { Locator, Page } from "@playwright/test";
import {
  menubarCommandItem,
  openAppWindow as openDockApp,
  paletteRow,
  windowID,
} from "../fixtures/os-navigation";
import {
  arrangeSplitFromCLI,
  browserClientId,
  desktopTabIds,
  nodeWindowIds,
  openFixtureWindows,
  openSessionWindowInAuthority,
  osShellRuntimeOptions,
  resizeSplitOf,
  showTab,
  splitHoldingWindow,
  splitWindowBeside,
  tabForWindow,
  windowManagerClient,
  windowManagerSnapshot,
} from "../fixtures/os-shell-wm";
import {
  barTabIds,
  boxCenter,
  createNamedSession,
  focusWindow,
  movePointer,
  openMenu,
  openPeerPage,
  prepareShell,
  requiredBox,
  startPointerDrag,
} from "../fixtures/os-shell-helpers";
import { osShellSelectors } from "../fixtures/selectors";
import { expect, test } from "../fixtures/test";

test.use({ runtimeOptions: osShellRuntimeOptions });

test("E2E-026: a CLI arrange builds one split tab whose weights render the same shares on every client", async ({
  appPage,
  browser,
  runtime,
}) => {
  await appPage.setViewportSize({ width: 1440, height: 900 });
  const workspace = await prepareShell(appPage, runtime);
  const second = await openPeerPage(browser, runtime);
  try {
    const loops = await openDockApp(appPage, "Loops", "loops");
    const loopsID = await windowID(loops);
    const agents = await openDockApp(appPage, "Agents", "agents");
    const agentsID = await windowID(agents);

    await arrangeSplitFromCLI(runtime, workspace.id, "desktop-default", [loopsID, agentsID]);
    await expect
      .poll(async () => {
        const tab = tabForWindow(await windowManagerSnapshot(runtime, workspace.id), loopsID);
        return tab?.root.kind === "split" ? nodeWindowIds(tab.root) : null;
      })
      .toEqual([loopsID, agentsID]);
    const tab = tabForWindow(await windowManagerSnapshot(runtime, workspace.id), loopsID);
    if (!tab) throw new Error("the arrange must leave both windows in one tab");

    // Each client lays the same weights over its own width (1440 and 1280 wide).
    const share = async (page: Page) => {
      const shell = osShellSelectors(page);
      const [left, right] = await Promise.all([
        shell.window(loopsID).boundingBox(),
        shell.window(agentsID).boundingBox(),
      ]);
      if (!left || !right) throw new Error("both split members must have visible bounds");
      return left.width / (left.width + right.width);
    };
    for (const page of [appPage, second]) {
      await osShellSelectors(page).tab(tab.id).click();
      await expect(osShellSelectors(page).window(loopsID)).toBeVisible();
      await expect(osShellSelectors(page).window(agentsID)).toBeVisible();
      await expect.poll(() => share(page)).toBeCloseTo(0.5, 1);
    }

    await resizeSplitOf(runtime, workspace.id, loopsID, -0.2);
    for (const page of [appPage, second]) {
      await expect.poll(() => share(page)).toBeCloseTo(0.3, 1);
    }
    const [firstBox, peerBox] = await Promise.all([
      osShellSelectors(appPage).window(loopsID).boundingBox(),
      osShellSelectors(second).window(loopsID).boundingBox(),
    ]);
    if (!firstBox || !peerBox) throw new Error("split members must have visible bounds");
    expect(Math.round(firstBox.width)).not.toBe(Math.round(peerBox.width));
  } finally {
    await second.context().close();
  }
});

test("E2E-011: a compact viewport shows one split member at a time and keeps its weights", async ({
  appPage,
  runtime,
}) => {
  const workspace = await prepareShell(appPage, runtime);
  const loops = await openDockApp(appPage, "Loops", "loops");
  const loopsID = await windowID(loops);
  const [agentsID] = await openFixtureWindows(runtime, workspace.id, ["agents"]);
  if (!agentsID) throw new Error("compact fixture must open a second window");
  await splitWindowBeside(runtime, workspace.id, agentsID, loopsID, "right");
  const shell = osShellSelectors(appPage);
  await expect(shell.window(loopsID)).toBeVisible();
  await expect(shell.window(agentsID)).toBeVisible();
  const before = tabForWindow(await windowManagerSnapshot(runtime, workspace.id), loopsID);
  if (before?.root.kind !== "split") throw new Error("compact fixture must hold one split tab");
  const members = appPage
    .locator(`[data-testid="os-window-${loopsID}"], [data-testid="os-window-${agentsID}"]`)
    .filter({ visible: true });

  // Below the breakpoint the split shows one member at a time behind its switcher.
  await appPage.setViewportSize({ width: 390, height: 844 });
  await expect(appPage.locator('[data-slot="os-dock-tabbar"]')).toBeVisible();
  await expect(appPage.getByLabel("Windows in this split")).toBeVisible();
  await expect(members).toHaveCount(1);
  const memberBox = await members.boundingBox();
  const viewport = appPage.viewportSize();
  if (!memberBox || !viewport) throw new Error("the shown member must be measurable");
  expect(Math.round(memberBox.width)).toBe(viewport.width);
  expect(
    tabForWindow(await windowManagerSnapshot(runtime, workspace.id), loopsID)?.root.weights
  ).toEqual(before.root.weights);

  // Back above the breakpoint both members return side by side.
  await appPage.setViewportSize({ width: 1280, height: 720 });
  await expect(members).toHaveCount(2);
  await expect(appPage.getByLabel("Windows in this split")).toHaveCount(0);
});

test.describe("Compact split switcher", () => {
  test.use({ hasTouch: true });

  test("keeps both ends of a long split reachable by touch and keyboard", async ({
    appPage,
    runtime,
  }) => {
    const { id } = await prepareShell(appPage, runtime);
    const start = "Pick the Pix QR layout for small screens";
    const end = "Review the checkout confirmation on a mobile device";
    const firstID = await openSessionWindowInAuthority(
      runtime,
      id,
      await createNamedSession(runtime, id, start)
    );
    const [terminalID] = await openFixtureWindows(runtime, id, ["terminal"]);
    if (!terminalID) throw new Error("The split needs a terminal.");
    const lastID = await openSessionWindowInAuthority(
      runtime,
      id,
      await createNamedSession(runtime, id, end)
    );
    await arrangeSplitFromCLI(runtime, id, "desktop-default", [firstID, terminalID, lastID]);
    await showTab(appPage, runtime, id, firstID);
    const shell = osShellSelectors(appPage);
    // The terminal's initial navigation can change the selected member during the first tap.
    await expect(shell.window(terminalID)).toHaveAttribute("data-instance-key", /^term-/);
    await appPage.setViewportSize({ width: 320, height: 800 });

    const rail = appPage.locator('[data-slot="os-split-member-switcher"]');
    const group = rail.getByRole("group", { name: "Windows in this split" });
    const first = group.getByRole("button", { name: start, exact: true });
    const last = group.getByRole("button", { name: end, exact: true });
    async function expectInsideRail(button: Locator) {
      const bounds = await requiredBox(rail);
      const item = await requiredBox(button);
      expect(item.x).toBeGreaterThanOrEqual(bounds.x);
      expect(item.x + item.width).toBeLessThanOrEqual(bounds.x + bounds.width);
      expect(item.y).toBeGreaterThanOrEqual(bounds.y);
      expect(item.y + item.height).toBeLessThanOrEqual(bounds.y + bounds.height);
    }

    await expect(last).toBeAttached();
    await expect.poll(() => rail.evaluate(el => el.scrollWidth > el.clientWidth)).toBe(true);
    await first.tap();
    await expect(shell.window(firstID)).toBeVisible();
    await expect(first).toHaveAttribute("aria-pressed", "true");
    await expectInsideRail(first);

    await first.press("Tab");
    const middle = group.getByRole("button").nth(1);
    await expect(middle).toBeFocused();
    await expectInsideRail(middle);
    await appPage.keyboard.press("Tab");
    await expect(last).toBeFocused();
    await expectInsideRail(last);
    await appPage.keyboard.press("Enter");
    await expect(shell.window(lastID)).toBeVisible();
    await expect(shell.window(firstID)).toBeHidden();
    await expect(last).toHaveAttribute("aria-pressed", "true");

    await first.tap();
    await expect(shell.window(firstID)).toBeVisible();
    await expectInsideRail(first);
  });
});

// Invariant: dragging a tab along the bar reorders it within its range and the order persists;
// the tab menu's Move ▸ Left takes it one place back; a pinned tab sits icon-only at the left after
// reload (US-004, US-005). Owner: tab drag store + `window.tab.reorder`; canonical suite: this file.
test("Tabs-split E2E-004: dragging a tab two positions persists its order; a pinned tab stays left", async ({
  appPage,
  runtime,
}) => {
  await appPage.setViewportSize({ width: 1440, height: 900 });
  const workspace = await prepareShell(appPage, runtime);
  // A fresh desktop has no tabs (#1799), so four windows make four tabs.
  await openFixtureWindows(runtime, workspace.id, ["loops", "agents", "marketplace", "loops"]);
  const shell = osShellSelectors(appPage);
  const order = desktopTabIds(
    await windowManagerSnapshot(runtime, workspace.id),
    "desktop-default"
  );
  expect(order.length).toBeGreaterThanOrEqual(4);
  // The first fixture tab leads and is active; drag an inactive fixture tab past two others.
  const moved = order[1] ?? "";
  const landing = order[3] ?? "";
  await expect(shell.tabs).toHaveCount(order.length);

  const from = await boxCenter(shell.tab(moved));
  const landingBox = await requiredBox(shell.tab(landing));
  await startPointerDrag(appPage, from);
  // Past the middle of the tab two places on: the dragged tab lands right after it.
  await movePointer(appPage, { x: landingBox.x + landingBox.width * 0.8, y: from.y });
  await expect(appPage.locator('[data-slot="os-tab-insertion"]')).toBeVisible();
  // Nothing activates during the drag.
  await expect(shell.tab(moved)).not.toHaveAttribute("aria-selected", "true");
  await appPage.mouse.up();

  const expected = [order[0], order[2], order[3], moved, ...order.slice(4)];
  await expect
    .poll(async () =>
      desktopTabIds(await windowManagerSnapshot(runtime, workspace.id), "desktop-default")
    )
    .toEqual(expected);
  await appPage.reload({ waitUntil: "domcontentloaded" });
  await expect(shell.tabs).toHaveCount(order.length);
  expect(await barTabIds(appPage)).toEqual(expected);

  // The tab menu's Move ▸ Left takes it one place back.
  await shell.tab(moved).click({ button: "right" });
  await appPage.getByTestId(`os-tab-move-menu-${moved}`).click();
  await appPage.getByRole("menuitem", { name: "Left", exact: true }).click();
  const movedLeft = [order[0], order[2], moved, order[3], ...order.slice(4)];
  await expect
    .poll(async () =>
      desktopTabIds(await windowManagerSnapshot(runtime, workspace.id), "desktop-default")
    )
    .toEqual(movedLeft);
  await expect.poll(() => barTabIds(appPage)).toEqual(movedLeft);

  await shell.tab(landing).click({ button: "right" });
  await appPage.getByRole("menuitem", { name: "Pin tab" }).click();
  await appPage.reload({ waitUntil: "domcontentloaded" });
  await expect(shell.tab(landing)).toHaveAttribute("data-pinned", "");
  await expect(shell.tabClose(landing)).toHaveCount(0);
  expect((await barTabIds(appPage))[0]).toBe(landing);
});

// Invariant: a tab dragged below the bar splits into the active tab at the nearest edge of the
// window under the pointer, and within 24px of the content's outer edge it becomes a full-height
// member at that root edge (US-007). Owner: drop-edge + drag store + `window.move`.
test("Tabs-split E2E-005: dropping tabs on a window's edge and on the content's outer edge splits them", async ({
  appPage,
  runtime,
}) => {
  await appPage.setViewportSize({ width: 1440, height: 900 });
  const workspace = await prepareShell(appPage, runtime);
  const [loopsID, agentsID, marketplaceID] = await openFixtureWindows(runtime, workspace.id, [
    "loops",
    "agents",
    "marketplace",
  ]);
  if (!loopsID || !agentsID || !marketplaceID) throw new Error("split fixture needs three tabs");
  const shell = osShellSelectors(appPage);
  await showTab(appPage, runtime, workspace.id, loopsID);

  const loopsBox = await requiredBox(shell.window(loopsID));
  await startPointerDrag(appPage, await boxCenter(shell.tabOfWindow(agentsID)));
  await movePointer(appPage, {
    x: loopsBox.x + loopsBox.width * 0.85,
    y: loopsBox.y + loopsBox.height / 2,
  });
  await expect(appPage.locator('[data-slot="os-drop-zone"][data-edge="right"]')).toBeVisible();
  await appPage.mouse.up();
  await expect
    .poll(async () => {
      const tab = tabForWindow(await windowManagerSnapshot(runtime, workspace.id), loopsID);
      return tab?.root.kind === "split"
        ? { axis: tab.root.axis, members: nodeWindowIds(tab.root), weights: tab.root.weights }
        : null;
    })
    .toEqual({ axis: "horizontal", members: [loopsID, agentsID], weights: [0.5, 0.5] });
  await expect(shell.window(loopsID)).toBeVisible();
  await expect(shell.window(agentsID)).toBeVisible();

  const layer = await requiredBox(appPage.locator('[data-slot="os-desk-layer"]'));
  await startPointerDrag(appPage, await boxCenter(shell.tabOfWindow(marketplaceID)));
  await movePointer(appPage, { x: layer.x + 8, y: layer.y + layer.height / 2 });
  await expect(appPage.locator('[data-slot="os-drop-zone-root"][data-edge="left"]')).toBeVisible();
  await appPage.mouse.up();
  await expect
    .poll(async () => {
      const tab = tabForWindow(await windowManagerSnapshot(runtime, workspace.id), loopsID);
      return tab?.root.kind === "split"
        ? { axis: tab.root.axis, members: (tab.root.children ?? []).map(nodeWindowIds) }
        : null;
    })
    .toEqual({ axis: "horizontal", members: [[marketplaceID], [loopsID], [agentsID]] });
});

// Invariant: dragging the active tab below the bar previews the previously active tab as the
// drop target, and Escape restores the active tab and order without a command (US-007.EC-1/EC-4).
test("Tabs-split E2E-006: dragging the active tab previews the previous tab and Escape restores it", async ({
  appPage,
  runtime,
}) => {
  await appPage.setViewportSize({ width: 1440, height: 900 });
  const workspace = await prepareShell(appPage, runtime);
  const [loopsID, agentsID] = await openFixtureWindows(runtime, workspace.id, ["loops", "agents"]);
  if (!loopsID || !agentsID) throw new Error("preview fixture needs two tabs");
  const shell = osShellSelectors(appPage);
  await showTab(appPage, runtime, workspace.id, loopsID);
  await showTab(appPage, runtime, workspace.id, agentsID);
  const before = await windowManagerSnapshot(runtime, workspace.id);

  const from = await boxCenter(shell.tabOfWindow(agentsID));
  const layer = await requiredBox(appPage.locator('[data-slot="os-desk-layer"]'));
  await startPointerDrag(appPage, from);
  await movePointer(appPage, { x: layer.x + layer.width * 0.6, y: layer.y + layer.height / 2 });
  await expect(shell.window(loopsID)).toBeVisible();
  await expect(shell.window(agentsID)).toBeHidden();
  await expect(appPage.locator('[data-slot="os-drag-ghost"]')).toBeVisible();

  await appPage.keyboard.press("Escape");
  await appPage.mouse.up();
  await expect(appPage.locator('[data-slot="os-drag-ghost"]')).toHaveCount(0);
  await expect(shell.tabOfWindow(agentsID)).toHaveAttribute("aria-selected", "true");
  await expect(shell.window(agentsID)).toBeVisible();
  await expect(shell.window(loopsID)).toBeHidden();
  const after = await windowManagerSnapshot(runtime, workspace.id);
  expect(desktopTabIds(after, "desktop-default")).toEqual(desktopTabIds(before, "desktop-default"));
  expect(tabForWindow(after, agentsID)?.root.kind).toBe("leaf");
});

// Invariant: a member's head dropped on a sibling's edge moves it there; with the swap modifier
// the two members trade places (US-008). Owner: drag store + `window.move` / `window.swap`.
test("Tabs-split E2E-007: a head dropped on a sibling's top edge stacks them, and Shift swaps them", async ({
  appPage,
  runtime,
}) => {
  await appPage.setViewportSize({ width: 1440, height: 900 });
  const workspace = await prepareShell(appPage, runtime);
  const [loopsID, agentsID] = await openFixtureWindows(runtime, workspace.id, ["loops", "agents"]);
  if (!loopsID || !agentsID) throw new Error("rearrange fixture needs two windows");
  await splitWindowBeside(runtime, workspace.id, agentsID, loopsID, "right");
  const shell = osShellSelectors(appPage);
  await showTab(appPage, runtime, workspace.id, loopsID);
  await expect(shell.window(agentsID)).toBeVisible();

  // The title is the head's grab surface; the head's centre may land on a picker or an action.
  const head = (windowId: string) =>
    shell.window(windowId).locator('[data-slot="os-window-head"] [data-slot="topbar-title"]');
  const loopsBox = await requiredBox(shell.window(loopsID));
  await startPointerDrag(appPage, await boxCenter(head(agentsID)));
  await movePointer(appPage, {
    x: loopsBox.x + loopsBox.width / 2,
    y: loopsBox.y + loopsBox.height * 0.2,
  });
  await expect(appPage.locator('[data-slot="os-drop-zone"][data-edge="top"]')).toBeVisible();
  await appPage.mouse.up();
  const arrangement = async () => {
    const tab = tabForWindow(await windowManagerSnapshot(runtime, workspace.id), loopsID);
    return tab?.root.kind === "split"
      ? { axis: tab.root.axis, members: nodeWindowIds(tab.root) }
      : null;
  };
  await expect.poll(arrangement).toEqual({ axis: "vertical", members: [agentsID, loopsID] });

  const target = await requiredBox(shell.window(loopsID));
  await startPointerDrag(appPage, await boxCenter(head(agentsID)));
  await appPage.keyboard.down("Shift");
  await movePointer(appPage, { x: target.x + target.width / 2, y: target.y + target.height / 2 });
  await expect(appPage.locator('[data-slot="os-drop-zone"][data-mode="swap"]')).toBeVisible();
  await appPage.mouse.up();
  await appPage.keyboard.up("Shift");
  await expect.poll(arrangement).toEqual({ axis: "vertical", members: [loopsID, agentsID] });
});

// Invariant: the palette's directional swap trades the focused member with its on-screen
// neighbour on that side, focus stays on the moved window, and one layout undo restores the places
// (#1658). Owner: `window.swap.*` client ops + `window.swap` / `layout.undo`.
test("Tabs-split #1658: palette Swap right trades the focused member with its neighbour, and undo restores it", async ({
  appPage,
  runtime,
}) => {
  await appPage.setViewportSize({ width: 1440, height: 900 });
  const workspace = await prepareShell(appPage, runtime);
  const [loopsID, agentsID, marketplaceID] = await openFixtureWindows(runtime, workspace.id, [
    "loops",
    "agents",
    "marketplace",
  ]);
  if (!loopsID || !agentsID || !marketplaceID) throw new Error("swap fixture needs three windows");
  await splitWindowBeside(runtime, workspace.id, agentsID, loopsID, "right");
  await splitWindowBeside(runtime, workspace.id, marketplaceID, agentsID, "right");
  const shell = osShellSelectors(appPage);
  await showTab(appPage, runtime, workspace.id, loopsID);
  const members = async () => {
    const tab = tabForWindow(await windowManagerSnapshot(runtime, workspace.id), loopsID);
    return tab ? nodeWindowIds(tab.root) : [];
  };
  await expect.poll(members).toEqual([loopsID, agentsID, marketplaceID]);
  const clientID = await browserClientId(appPage);
  const focused = async () =>
    (await windowManagerClient(runtime, workspace.id, clientID)).focused_window_id;
  await focusWindow(appPage, shell.window(loopsID));
  await expect.poll(focused).toBe(loopsID);

  const runPaletteCommand = async (query: string, commandId: string) => {
    await appPage.keyboard.press("ControlOrMeta+K");
    const palette = appPage.getByTestId("os-command-palette");
    await expect(palette).toBeVisible();
    await palette.getByPlaceholder("Search apps, sessions, messages, and actions…").fill(query);
    await paletteRow(palette, commandId).click();
    await expect(palette).toHaveCount(0);
  };

  await runPaletteCommand("swap", "window.swap.right");
  await expect.poll(members).toEqual([agentsID, loopsID, marketplaceID]);
  await expect.poll(focused).toBe(loopsID);

  await runPaletteCommand("undo layout", "layout.undo");
  await expect.poll(members).toEqual([loopsID, agentsID, marketplaceID]);
});

// Invariant: a seam drag changes only its two sides' shares and persists; a double-click
// balances them; arrow keys move a focused seam; Escape mid-drag cancels it (US-009). Owner: seam hook + `layout.resize`
// and `layout.balance`.
test("Tabs-split E2E-008: seam drag persists, double-click balances, and arrow keys resize", async ({
  appPage,
  runtime,
}) => {
  await appPage.setViewportSize({ width: 1440, height: 900 });
  const workspace = await prepareShell(appPage, runtime);
  const [loopsID, agentsID] = await openFixtureWindows(runtime, workspace.id, ["loops", "agents"]);
  if (!loopsID || !agentsID) throw new Error("seam fixture needs two windows");
  await splitWindowBeside(runtime, workspace.id, agentsID, loopsID, "right");
  const shell = osShellSelectors(appPage);
  await showTab(appPage, runtime, workspace.id, loopsID);
  const seam = appPage.locator('[data-slot="os-split-seam"][role="separator"]:visible');
  await expect(seam).toHaveCount(1);
  const leading = async () =>
    splitHoldingWindow(await windowManagerSnapshot(runtime, workspace.id), loopsID)?.weights?.[0] ??
    0;

  const from = await boxCenter(seam);
  await startPointerDrag(appPage, from);
  await movePointer(appPage, { x: from.x + 150, y: from.y });
  await expect(seam).toHaveAttribute("data-state", "drag");
  await appPage.mouse.up();
  await expect.poll(leading).toBeGreaterThan(0.55);
  const committed = await leading();
  await appPage.reload({ waitUntil: "domcontentloaded" });
  await expect(shell.window(loopsID)).toBeVisible();
  const share = async () => {
    const [left, right] = await Promise.all([
      requiredBox(shell.window(loopsID)),
      requiredBox(shell.window(agentsID)),
    ]);
    return left.width / (left.width + right.width);
  };
  await expect.poll(share).toBeCloseTo(committed, 1);

  await seam.dblclick();
  await expect.poll(leading).toBeCloseTo(0.5, 3);

  await seam.focus();
  await appPage.keyboard.press("ArrowRight");
  await expect.poll(leading).toBeCloseTo(0.52, 3);
  await expect(seam).toHaveAttribute("aria-valuenow", "52");

  // Escape mid-drag cancels: the panes return to their shares and the release commits nothing.
  const revision = async () => (await windowManagerSnapshot(runtime, workspace.id)).revision;
  const before = await revision();
  const pressAt = await boxCenter(seam);
  await startPointerDrag(appPage, pressAt);
  await movePointer(appPage, { x: pressAt.x + 150, y: pressAt.y });
  await expect(seam).toHaveAttribute("data-state", "drag");
  await expect.poll(share).toBeGreaterThan(0.57);
  await appPage.keyboard.press("Escape");
  await expect(seam).not.toHaveAttribute("data-state", "drag");
  await appPage.mouse.up();
  await expect.poll(share).toBeCloseTo(0.52, 1);
  expect(await revision()).toBe(before);
  expect(await leading()).toBeCloseTo(0.52, 3);
});

// Invariant: a split member leaves for its own tab, right after the split, by its head button,
// the Window menu or a head dropped on the bar; closing a member collapses the split and reopening
// restores it on the same side (US-010, US-011, US-006.AC-3). Owner: window head, tab drag store
// and `window.move` placement tab; canonical suite: this file.
test("Tabs-split E2E-009: Move to new tab unsplits a member, and a closed member reopens on its side", async ({
  appPage,
  runtime,
}) => {
  await appPage.setViewportSize({ width: 1440, height: 900 });
  const workspace = await prepareShell(appPage, runtime);
  const [loopsID, agentsID] = await openFixtureWindows(runtime, workspace.id, ["loops", "agents"]);
  if (!loopsID || !agentsID) throw new Error("unsplit fixture needs two windows");
  const shell = osShellSelectors(appPage);
  const members = async () => {
    const tab = tabForWindow(await windowManagerSnapshot(runtime, workspace.id), loopsID);
    return tab ? nodeWindowIds(tab.root) : [];
  };
  const unsplit = async () => {
    const snapshot = await windowManagerSnapshot(runtime, workspace.id);
    const order = desktopTabIds(snapshot, "desktop-default");
    const loopsTab = tabForWindow(snapshot, loopsID);
    const agentsTab = tabForWindow(snapshot, agentsID);
    return {
      loops: loopsTab ? nodeWindowIds(loopsTab.root) : [],
      agents: agentsTab ? nodeWindowIds(agentsTab.root) : [],
      next: order.indexOf(agentsTab?.id ?? "") === order.indexOf(loopsTab?.id ?? "") + 1,
    };
  };
  const twoTabs = { loops: [loopsID], agents: [agentsID], next: true };
  const splitAgain = async () => {
    await splitWindowBeside(runtime, workspace.id, agentsID, loopsID, "right");
    await expect.poll(members).toEqual([loopsID, agentsID]);
    await showTab(appPage, runtime, workspace.id, loopsID);
    await expect(shell.window(agentsID)).toBeVisible();
  };
  const moveToNewTab = (windowId: string) =>
    shell.window(windowId).getByRole("button", { name: "Move to new tab" });

  // The head's button.
  await splitAgain();
  await expect(moveToNewTab(loopsID)).toBeVisible();
  await moveToNewTab(agentsID).click();
  await expect.poll(unsplit).toEqual(twoTabs);
  await showTab(appPage, runtime, workspace.id, loopsID);
  // A window alone in its tab offers no way out of a split.
  await expect(moveToNewTab(loopsID)).toHaveCount(0);

  // The Window menu acts on the focused member.
  await splitAgain();
  await focusWindow(appPage, shell.window(agentsID));
  await openMenu(appPage, "Window");
  await menubarCommandItem(appPage, "window.unsplit").click();
  await expect.poll(unsplit).toEqual(twoTabs);

  // A head dropped on the bar becomes its own tab at the marker.
  await splitAgain();
  const lastTab = await requiredBox(shell.tabs.last());
  // Grab the head by its title: its controls (pickers, actions) never start a drag.
  const head = shell
    .window(agentsID)
    .locator('[data-slot="os-window-head"] [data-slot="topbar-title"]');
  await startPointerDrag(appPage, await boxCenter(head));
  await movePointer(appPage, {
    x: lastTab.x + lastTab.width * 0.8,
    y: lastTab.y + lastTab.height / 2,
  });
  await expect(appPage.locator('[data-slot="os-tab-insertion"]')).toBeVisible();
  await appPage.mouse.up();
  await expect.poll(unsplit).toEqual(twoTabs);

  // Closing a member collapses the split; reopening puts it back on the same side.
  await splitAgain();
  await shell.window(agentsID).getByRole("button", { name: "Close window" }).click();
  await expect.poll(members).toEqual([loopsID]);
  await expect(shell.window(agentsID)).toHaveCount(0);
  await expect(shell.window(loopsID)).toBeVisible();
  await appPage.keyboard.press("ControlOrMeta+Shift+T");
  await expect.poll(members).toEqual([loopsID, agentsID]);
  await expect(shell.window(agentsID)).toBeVisible();
  const [left, right] = await Promise.all([
    requiredBox(shell.window(loopsID)),
    requiredBox(shell.window(agentsID)),
  ]);
  expect(left.x).toBeLessThan(right.x);
});

// Invariant: inside a split the arrows move focus between members, the tile shortcut sends the
// focused member to the tab's root edge, "Split with ▸" joins another tab, and undo/redo replay a
// split (US-012). Owner: shortcut dispatch, tab menu and `window.move`/`layout.undo`.
test("Tabs-split E2E-010: directional focus, tile left, Split with, and undo/redo of a split", async ({
  appPage,
  runtime,
}) => {
  // `meta+KeyZ` follows the platform's primary modifier; pin the Mac one as E2E-003 does.
  await appPage.addInitScript(() => {
    Object.defineProperty(Navigator.prototype, "platform", { get: () => "MacIntel" });
  });
  await appPage.reload({ waitUntil: "domcontentloaded" });
  await appPage.setViewportSize({ width: 1440, height: 900 });
  const workspace = await prepareShell(appPage, runtime);
  const [loopsID, agentsID] = await openFixtureWindows(runtime, workspace.id, [
    "loops",
    "agents",
    "marketplace",
  ]);
  if (!loopsID || !agentsID) throw new Error("split shortcut fixture needs three tabs");
  const shell = osShellSelectors(appPage);
  await showTab(appPage, runtime, workspace.id, loopsID);
  const opened = await windowManagerSnapshot(runtime, workspace.id);
  const loopsTab = opened.windows[loopsID]?.tab_id ?? "";
  const agentsTab = opened.windows[agentsID]?.tab_id ?? "";
  const tabMembers = async (windowId: string) => {
    const tab = tabForWindow(await windowManagerSnapshot(runtime, workspace.id), windowId);
    return tab ? nodeWindowIds(tab.root) : [];
  };

  // Split with ▸ joins the chosen tab to this one's right.
  await shell.tab(loopsTab).click({ button: "right" });
  await appPage.getByTestId(`os-tab-split-with-menu-${loopsTab}`).click();
  await appPage.getByTestId(`os-tab-split-with-${agentsTab}`).click();
  await expect.poll(() => tabMembers(loopsID)).toEqual([loopsID, agentsID]);
  await expect(shell.tab(agentsTab)).toHaveCount(0);
  await expect(shell.window(agentsID)).toBeVisible();

  // Undo takes the split back; redo replays it.
  await focusWindow(appPage, shell.window(loopsID));
  await appPage.keyboard.press("Meta+KeyZ");
  await expect.poll(() => tabMembers(loopsID)).toEqual([loopsID]);
  await expect.poll(() => tabMembers(agentsID)).toEqual([agentsID]);
  await appPage.keyboard.press("Meta+Shift+KeyZ");
  await expect.poll(() => tabMembers(loopsID)).toEqual([loopsID, agentsID]);
  await expect(shell.window(agentsID)).toBeVisible();

  // The arrows move focus between members.
  const clientID = await browserClientId(appPage);
  const focused = async () =>
    (await windowManagerClient(runtime, workspace.id, clientID)).focused_window_id;
  await focusWindow(appPage, shell.window(loopsID));
  await expect.poll(focused).toBe(loopsID);
  await appPage.keyboard.press("Control+ArrowRight");
  await expect.poll(focused).toBe(agentsID);
  await appPage.keyboard.press("Control+ArrowLeft");
  await expect.poll(focused).toBe(loopsID);

  // Tile left sends the focused member to the tab's left edge.
  await appPage.keyboard.press("Control+ArrowRight");
  await expect.poll(focused).toBe(agentsID);
  await appPage.keyboard.press("Control+Alt+ArrowLeft");
  await expect.poll(() => tabMembers(loopsID)).toEqual([agentsID, loopsID]);
});
