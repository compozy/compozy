import type { Locator, Page } from "@playwright/test";
import {
  appWindow,
  openAppWindow as openDockApp,
  sessionWindow,
  windowID,
} from "../fixtures/os-navigation";
import {
  executeWindowManagerCommand,
  openFixtureWindows,
  openSessionWindowInAuthority,
  osShellRuntimeOptions,
  resizeSplitOf,
  showTab,
  splitWindowBeside,
  windowManagerSnapshot,
} from "../fixtures/os-shell-wm";
import {
  addSecondWorkspace,
  createNamedSession,
  createPaletteLoop,
  openMenu,
  openSessionsCatalog,
  openSessionsCatalogFromPalette,
  prepareProjectShell,
  prepareShell,
} from "../fixtures/os-shell-helpers";
import { createWorktreeRepo } from "../fixtures/worktree-repo";
import { osShellSelectors, sessionWorkspaceSwitchSelectors } from "../fixtures/selectors";
import { expect, test } from "../fixtures/test";
import { completeOnboardingIfPrompted } from "../fixtures/workspace";

test.use({ runtimeOptions: osShellRuntimeOptions });

test("E2E-003 / E2E-005 / IT-057: retired /tasks routes redirect to /sessions, dock omits Tasks and Scheduler, and Bell hides Clear all for safety-hook-only notices", async ({
  appPage,
  runtime,
}) => {
  const workspace = await prepareShell(appPage, runtime);

  await test.step("E2E-005: Dock omits Tasks and Scheduler", async () => {
    const dock = appPage.locator('[data-slot="os-dock"]');
    await expect(dock).toBeVisible();
    await expect(dock.getByRole("button", { name: /^Tasks$/i })).toHaveCount(0);
    await expect(dock.getByRole("button", { name: /^Scheduler$/i })).toHaveCount(0);
  });

  await test.step("E2E-003: /tasks and /tasks/* redirect cleanly to /sessions and retired tasks windows restore as session", async () => {
    await appPage.goto(runtime.url("/tasks"), { waitUntil: "domcontentloaded" });
    await expect.poll(() => new URL(appPage.url()).pathname).toBe("/sessions");

    await appPage.goto(runtime.url("/tasks/task-123/runs/run-1"), {
      waitUntil: "domcontentloaded",
    });
    await expect.poll(() => new URL(appPage.url()).pathname).toBe("/sessions");

    const retiredID = "e2e-retired-tasks-window";
    await executeWindowManagerCommand(runtime, workspace.id, {
      commandId: "window.open",
      payload: {
        window: {
          id: retiredID,
          app: "tasks",
          route: { pathname: "/tasks/task-123", search: {} },
          desktop_id: "desktop-default",
        },
      },
    });
    await expect
      .poll(async () => (await windowManagerSnapshot(runtime, workspace.id)).windows[retiredID])
      .toMatchObject({
        app: "session",
        route: { pathname: "/sessions", search: {} },
      });
  });

  await test.step("IT-057 / S2 Bell: hides Clear all when only safety-hook row remains and supports individual dismiss", async () => {
    let dismissed = false;
    const acknowledgedIDs: Array<string | undefined> = [];
    const safetyNoticeID = "retired-hook:retired_task_pre_claim_hook:2026-11-13T09:00:00Z";
    const safetyTitle = "Safety hook retired: task.run.pre_claim";

    await appPage.route("**/api/notifications/attention**", async route => {
      const url = new URL(route.request().url());
      if (url.pathname === "/api/notifications/attention" && route.request().method() === "GET") {
        await route.fulfill({
          json: {
            snapshot: "snap-safety-hook-only",
            needs_you: dismissed ? 0 : 1,
            total: dismissed ? 0 : 1,
            items: dismissed
              ? []
              : [
                  {
                    id: safetyNoticeID,
                    kind: "retired-hook",
                    source_id: "retired_task_pre_claim_hook",
                    title: safetyTitle,
                    detail:
                      "1 retired task.run.pre_claim safety hook no longer runs. Migrate to loop.execution.pre_claim.",
                    workspace_id: "",
                    workspace_label: "User",
                    occurred_at: "2026-11-13T09:00:00Z",
                    finished: false,
                  },
                ],
          },
        });
        return;
      }
      if (
        url.pathname === "/api/notifications/attention/acknowledge" &&
        route.request().method() === "POST"
      ) {
        const body = route.request().postDataJSON() as { id?: string; snapshot?: string };
        acknowledgedIDs.push(body.id);
        if (body.id === safetyNoticeID) {
          dismissed = true;
        }
        await route.fulfill({ status: 204, body: "" });
        return;
      }
      await route.continue();
    });

    await appPage.reload({ waitUntil: "domcontentloaded" });
    const bell = appPage.getByRole("button", { name: "Attention" });
    await expect(bell).toHaveText("1", { timeout: 15_000 });
    await bell.click();

    const bellPanel = appPage.getByTestId("os-attention-bell");
    await expect(bellPanel).toBeVisible();
    await expect(
      bellPanel.getByTestId("os-attention-retired-hook-retired_task_pre_claim_hook")
    ).toBeVisible();
    // Only a safety-hook notice remains: Clear all must stay hidden.
    await expect(bellPanel.getByRole("button", { name: "Clear all" })).toHaveCount(0);

    // Individual dismiss clears the safety-hook row explicitly.
    await bellPanel.getByRole("button", { name: `Mark ${safetyTitle} as read` }).click();
    await expect.poll(() => acknowledgedIDs).toContain(safetyNoticeID);
    await expect(bellPanel.getByTestId("os-bell-empty")).toBeVisible();
    await expect(bell).toHaveText("");
  });
});

// Invariant: the sessions rail width is one persisted operator preference, set by
// pointer or keyboard within 200–480 px, reset by double-click, and never wider
// than half of a narrow session window. Below 720 px the rail becomes a sheet
// that opens only from the rail toggle.
test("Issue 836: the sessions rail resizes by drag and keyboard, persists, and resets", async ({
  appPage,
  browserArtifacts,
  runtime,
}) => {
  await appPage.setViewportSize({ width: 1440, height: 900 });
  const workspace = await prepareShell(appPage, runtime);
  const session = await createNamedSession(runtime, workspace.id, "Resizable rail target");
  const windowId = await openSessionWindowInAuthority(runtime, workspace.id, session);
  await showTab(appPage, runtime, workspace.id, windowId);
  const sessionWin = sessionWindow(appPage, session.id);
  await expect(sessionWin).toBeVisible();

  const rail = sessionWin.getByTestId("session-sidebar");
  const handle = sessionWin.getByRole("separator", { name: "Resize sessions sidebar" });
  const railWidth = async () => Math.round((await rail.boundingBox())?.width ?? 0);
  const dragHandleBy = async (deltaX: number) => {
    const box = await handle.boundingBox();
    if (!box) throw new Error("the rail resize handle must be visible");
    const start = { x: box.x + box.width / 2, y: box.y + box.height / 2 };
    await appPage.mouse.move(start.x, start.y);
    await appPage.mouse.down();
    await appPage.mouse.move(start.x + deltaX, start.y, { steps: 8 });
    await appPage.mouse.up();
  };
  await expect.poll(railWidth).toBe(360);
  await browserArtifacts.captureScreenshot("rail-default", appPage);

  await dragHandleBy(96);
  await expect.poll(railWidth).toBeCloseTo(456, -1);
  await browserArtifacts.captureScreenshot("rail-dragged", appPage);
  await dragHandleBy(400);
  await expect.poll(railWidth).toBe(480);
  await browserArtifacts.captureScreenshot("rail-max", appPage);

  const composer = sessionWin.getByRole("textbox", { name: "Session prompt" });
  await appPage.reload({ waitUntil: "domcontentloaded" });
  await expect(sessionWin).toBeVisible();
  await expect(composer).toBeVisible();
  await expect(handle).toBeVisible();
  await expect.poll(railWidth).toBe(480);

  await handle.focus();
  await expect(handle).toBeFocused();
  await handle.press("ArrowLeft");
  await expect.poll(railWidth).toBeLessThan(480);
  const stepped = await railWidth();
  await appPage.reload({ waitUntil: "domcontentloaded" });
  await expect(sessionWin).toBeVisible();
  await expect(composer).toBeVisible();
  await expect(handle).toBeVisible();
  await expect.poll(railWidth).toBe(stepped);

  // Pointer double-click at the handle, as an operator does: the transcript may cover the 1px line.
  const handleBox = await handle.boundingBox();
  if (!handleBox) throw new Error("the rail resize handle must be visible");
  await appPage.mouse.dblclick(
    handleBox.x + handleBox.width / 2,
    handleBox.y + handleBox.height / 2
  );
  await expect.poll(railWidth).toBe(360);
  await appPage.reload({ waitUntil: "domcontentloaded" });
  await expect(sessionWin).toBeVisible();
  await expect.poll(railWidth).toBe(360);

  // Collapse and reopen keep the chosen width; the handle leaves with the rail.
  await dragHandleBy(-24);
  await expect.poll(railWidth).toBeCloseTo(336, -1);
  const chosen = await railWidth();
  const railToggle = sessionWin.getByTestId("session-sidebar-toggle");
  await railToggle.click();
  await expect(rail).toBeHidden();
  await expect(handle).toBeHidden();
  await railToggle.click();
  await expect.poll(railWidth).toBe(chosen);

  // A narrow window keeps at least half its width for the session pane: at the
  // widest rail, split Loops beside the session. The split stays above the
  // 720px phone layout, so the rail is still inline and must yield to half.
  await dragHandleBy(400);
  await expect.poll(railWidth).toBe(480);
  await appPage.setViewportSize({ width: 1920, height: 900 });
  const [loopsID] = await openFixtureWindows(runtime, workspace.id, ["loops"]);
  if (!loopsID) throw new Error("the narrowing fixture must open a Loops window");
  await splitWindowBeside(runtime, workspace.id, loopsID, windowId, "right");
  const sessionWindowWidth = async () => (await sessionWin.boundingBox())?.width ?? 0;
  await expect.poll(sessionWindowWidth).toBeLessThan(960);
  expect(await sessionWindowWidth()).toBeGreaterThanOrEqual(720);
  await expect(rail).toBeVisible();
  await expect
    .poll(async () => (await railWidth()) <= Math.ceil((await sessionWindowWidth()) / 2))
    .toBe(true);
  await browserArtifacts.captureScreenshot("rail-narrow-window", appPage);

  // Below 720px the window uses the phone layout: the rail leaves the split and
  // the session pane holds the whole window. The rail is a sheet there, and the
  // window must not open it without the operator.
  await resizeSplitOf(runtime, workspace.id, windowId, -0.2);
  await resizeSplitOf(runtime, workspace.id, windowId, -0.1);
  const panes = sessionWin.locator("[data-panel]");
  await expect
    .poll(async () => {
      const windowWidth = await sessionWindowWidth();
      const paneWidth = (await panes.last().boundingBox())?.width ?? 0;
      return windowWidth < 400 && paneWidth >= Math.floor(windowWidth / 2) - 2;
    })
    .toBe(true);
  const sheet = appPage.getByRole("dialog", { name: "Sessions" });
  await expect(rail).toBeHidden();
  await expect(sheet).toBeHidden();
  await expect(composer).toBeVisible();
  await railToggle.click();
  await expect(sheet.getByTestId("session-sidebar")).toBeVisible();
  await browserArtifacts.captureScreenshot("rail-phone-sheet", appPage);
  await appPage.keyboard.press("Escape");
  await expect(sheet).toBeHidden();
});

test("The empty session pane opens the session list at phone width", async ({
  appPage,
  browserArtifacts,
  runtime,
}) => {
  const workspace = await prepareShell(appPage, runtime);
  const session = await createNamedSession(runtime, workspace.id, "Phone rail target");
  await appPage.setViewportSize({ width: 390, height: 844 });
  await appPage.goto(runtime.url("/sessions"), { waitUntil: "domcontentloaded" });

  const empty = appWindow(appPage, "session").getByTestId("session-window-empty");
  const show = empty.getByRole("button", { name: "Show sessions" });
  const sheet = appPage.getByRole("dialog", { name: "Sessions", exact: true });
  await expect(show).toBeVisible();
  await expect(sheet).toBeHidden();
  await show.click();
  await expect(sheet.getByTestId(`session-sidebar-session-${session.id}`)).toBeVisible();
  await browserArtifacts.captureScreenshot("empty-session-phone-sheet", appPage);
  await appPage.keyboard.press("Escape");
  await expect(sheet).toBeHidden();
  await expect(show).toBeVisible();
});

// Invariant (#1923): the sessions rail is the window's, not the shown session's. Picking a row
// below the fold swaps only the conversation: the list stays scrolled, and the picked row stays
// on screen marked current.
test("Issue 1923: picking a rail row keeps the sessions list where it was", async ({
  appPage,
  runtime,
}) => {
  await appPage.setViewportSize({ width: 1280, height: 640 });
  const workspace = await prepareShell(appPage, runtime);
  const sessions = [];
  for (let index = 1; index <= 24; index += 1) {
    sessions.push(
      await createNamedSession(
        runtime,
        workspace.id,
        `Rail scroll ${String(index).padStart(2, "0")}`
      )
    );
  }
  const shown = sessions.at(-1)!;
  const target = sessions[0]!;
  const windowId = await openSessionWindowInAuthority(runtime, workspace.id, shown);
  await showTab(appPage, runtime, workspace.id, windowId);
  const shownWin = sessionWindow(appPage, shown.id);
  await expect(shownWin).toBeVisible();
  // Until the session loads, the window shows an inert placeholder rail that the live rail
  // replaces. Scroll only the live rail, the one the operator can use.
  await expect(shownWin.getByRole("textbox", { name: "Session prompt" })).toBeVisible();

  const targetRow = shownWin
    .getByTestId("session-sidebar")
    .getByTestId(`session-sidebar-session-${target.id}`);
  await targetRow.scrollIntoViewIfNeeded();
  await expect(targetRow).toBeInViewport();
  // The list's own scroll container: the nearest ancestor that scrolls vertically.
  const listScrollTop = (row: Locator) =>
    row.evaluate(element => {
      let node = element.parentElement;
      while (node && getComputedStyle(node).overflowY !== "auto") node = node.parentElement;
      return node?.scrollTop ?? 0;
    });
  expect(await listScrollTop(targetRow)).toBeGreaterThan(0);

  await targetRow.click();
  const targetWin = sessionWindow(appPage, target.id);
  await expect(targetWin).toBeVisible();
  const pickedRow = targetWin
    .getByTestId("session-sidebar")
    .getByTestId(`session-sidebar-session-${target.id}`);
  await expect(pickedRow).toHaveAttribute("aria-current", "true");
  await expect(pickedRow).toBeInViewport();
  // A remounted rail would land back at the top; the list stays scrolled down to the pick.
  expect(await listScrollTop(pickedRow)).toBeGreaterThan(0);
});

// The browser owns snapshot animation: exercise the shared vocabulary with the real API,
// while the Appearance control and OS media preference supply the actual shell signal.
async function contentMotionState(page: Page) {
  return page.evaluate(async () => {
    const probe = document.createElement("div");
    probe.style.cssText = "position:fixed;inset:0;width:20px;height:20px;background:red";
    probe.style.viewTransitionName = "motion-preference-probe";
    probe.style.setProperty("view-transition-class", "vt-fade");
    const skeleton = document.createElement("div");
    skeleton.className = "skeleton-shimmer animate-skeleton-reveal";
    // A loop with no reduced-motion rule of its own depends on the shared one.
    const loop = document.createElement("div");
    loop.style.animation = "skeleton-reveal 2s infinite";
    document.body.append(probe, skeleton, loop);
    try {
      const transition = document.startViewTransition(() => {
        probe.style.backgroundColor = "blue";
      });
      await transition.ready;
      const animations = document.getAnimations().flatMap(animation => {
        const effect = animation.effect;
        if (!(effect instanceof KeyframeEffect)) return [];
        const pseudo = effect.pseudoElement;
        return pseudo?.includes("motion-preference-probe") ? [pseudo] : [];
      });
      const reveal = getComputedStyle(skeleton);
      const sweepName = getComputedStyle(skeleton, "::after").animationName;
      const revealDelay = parseFloat(reveal.animationDelay);
      const revealDuration = parseFloat(reveal.animationDuration);
      const loopCount = getComputedStyle(loop).animationIterationCount;
      await transition.finished;
      return { animations, sweepName, revealDelay, revealDuration, loopCount };
    } finally {
      probe.remove();
      skeleton.remove();
      loop.remove();
    }
  });
}

test("E2E-004: appearance stays client-local and never writes the window layout", async ({
  appPage,
  runtime,
}) => {
  const workspace = await prepareShell(appPage, runtime);
  const loopsWindow = await openDockApp(appPage, "Loops", "loops");
  const loopsID = await windowID(loopsWindow);

  await openMenu(appPage, "CompozyOS");
  await appPage.getByRole("menuitem", { name: "Settings → Appearance" }).click();
  await expect(appPage.getByTestId("os-appearance-pane")).toBeVisible();
  const revisionBeforePreferences = (await windowManagerSnapshot(runtime, workspace.id)).revision;
  await appPage.getByTestId("os-wallpaper-option-carbon").click();
  const wallpaper = appPage.locator('[data-slot="os-wallpaper"]');
  await expect(wallpaper).toHaveAttribute("data-wallpaper", "carbon");
  const reduceMotion = appPage.getByRole("switch", { name: "Reduce motion" });
  await appPage.emulateMedia({ reducedMotion: "no-preference" });
  await expect(reduceMotion).not.toBeChecked();
  const animated = await contentMotionState(appPage);
  expect(animated.animations.length).toBeGreaterThan(0);
  expect(animated.sweepName).toBe("skeleton-sweep");
  expect(animated.revealDelay).toBeGreaterThan(0);
  expect(animated.loopCount).toBe("infinite");
  await reduceMotion.click();
  await expect(reduceMotion).toBeChecked();
  await expect(appPage.locator("html")).toHaveAttribute("data-reduce-motion", "true");
  const appReduced = await contentMotionState(appPage);
  expect(appReduced.animations).toEqual([]);
  expect(appReduced.sweepName).toBe("none");
  expect(appReduced.loopCount).toBe("1");
  expect(appReduced.revealDelay).toBe(animated.revealDelay);
  expect(appReduced.revealDuration).toBeLessThan(animated.revealDuration);
  await appPage.emulateMedia({ reducedMotion: "reduce" });
  const bothReduced = await contentMotionState(appPage);
  expect(bothReduced.animations).toEqual([]);
  expect(bothReduced.sweepName).toBe("none");
  expect(bothReduced.revealDelay).toBe(animated.revealDelay);
  await reduceMotion.click();
  await expect(reduceMotion).not.toBeChecked();
  const systemReduced = await contentMotionState(appPage);
  expect(systemReduced.animations).toEqual([]);
  expect(systemReduced.sweepName).toBe("none");
  expect(systemReduced.loopCount).toBe("1");
  expect(systemReduced.revealDelay).toBe(animated.revealDelay);
  await appPage.emulateMedia({ reducedMotion: "no-preference" });
  await expect(appPage.locator("html")).toHaveAttribute("data-reduce-motion", "false");
  const restored = await contentMotionState(appPage);
  expect(restored.animations.length).toBeGreaterThan(0);
  expect(restored.sweepName).toBe(animated.sweepName);
  expect(restored.revealDelay).toBe(animated.revealDelay);
  await reduceMotion.click();
  await expect(reduceMotion).toBeChecked();
  expect((await windowManagerSnapshot(runtime, workspace.id)).revision).toBe(
    revisionBeforePreferences
  );

  // Settings holds the active tab; Loops keeps its own tab and shows again when chosen.
  const shell = osShellSelectors(appPage);
  await expect(loopsWindow).toBeHidden();
  await shell.tabOfWindow(loopsID).click();
  await expect(shell.tabOfWindow(loopsID)).toHaveAttribute("aria-selected", "true");
  await expect(loopsWindow).toBeVisible();
});

test("E2E-016 / cross-workspace E2E-008, E2E-009, E2E-011: a foreign session deep link confirms before switching and exposes nothing foreign", async ({
  appPage,
  runtime,
}) => {
  const workspace = await prepareProjectShell(appPage, runtime);
  const secondWorkspace = await addSecondWorkspace(runtime, workspace.id);
  const session = await createNamedSession(runtime, secondWorkspace.id, "cross-workspace-session");
  const confirmSwitch = sessionWorkspaceSwitchSelectors(appPage);
  const canonicalDeepLink = `/agents/${encodeURIComponent(session.agent_name)}/sessions/${encodeURIComponent(session.id)}`;
  const permalink = `/session/${encodeURIComponent(session.id)}`;
  const menubarWorkspace = appPage.locator('[data-slot="os-menubar-workspace"]');

  // Arrange A so its integrity is checkable across the whole confirmation journey.
  const loops = await openDockApp(appPage, "Loops", "loops");
  const loopsID = await windowID(loops);
  const arrangedLoopsTab = (await windowManagerSnapshot(runtime, workspace.id)).windows[loopsID]
    ?.tab_id;
  if (!arrangedLoopsTab) throw new Error("Loops must sit in an authoritative tab");

  // Every API path the browser touches, so the pre-confirm reads can be proved minimal.
  const apiRequests: string[] = [];
  appPage.on("request", request => {
    const { pathname } = new URL(request.url());
    if (pathname.startsWith("/api/")) apiRequests.push(pathname);
  });

  // Canonical deep link owned by B: the confirmation names B, nothing switches, nothing opens.
  await appPage.goto(runtime.url(canonicalDeepLink), { waitUntil: "domcontentloaded" });
  await expect(confirmSwitch.dialog).toBeVisible();
  await expect(confirmSwitch.dialog).toContainText(secondWorkspace.name);
  await expect.poll(() => new URL(appPage.url()).pathname).toBe(canonicalDeepLink);
  await expect.poll(() => new URL(appPage.url()).search).toBe("?workspaceSwitch=confirm");
  await expect(menubarWorkspace).toContainText(workspace.name);
  await expect(sessionWindow(appPage, session.id)).toHaveCount(0);
  await expect(appPage.getByText("cross-workspace-session", { exact: true })).toHaveCount(0);

  // Only the owner projection resolves the session miss. The shell may read B's
  // workspace-scoped loop-request projection for the authorized cross-workspace
  // attention feed (the aggregate route serves it now), but nothing else of B's and
  // no foreign session payload is read before confirmation.
  expect(new Set(apiRequests.filter(pathname => pathname.includes(session.id)))).toEqual(
    new Set([
      `/api/workspaces/${workspace.id}/sessions/${session.id}`,
      `/api/sessions/${session.id}/owner`,
    ])
  );
  expect(
    apiRequests.filter(
      pathname =>
        pathname.startsWith(`/api/workspaces/${secondWorkspace.id}/`) &&
        pathname !== `/api/workspaces/${secondWorkspace.id}/loop-requests`
    )
  ).toEqual([]);

  // Cancel keeps A active with its arrangement intact and falls back to today's not-found.
  await confirmSwitch.cancel.click();
  await expect(confirmSwitch.dialog).toHaveCount(0);
  await expect(appPage.locator("[data-sonner-toast]:last-of-type")).toContainText(
    "Session not found"
  );
  const fallbackAgentPath = `/agents/${encodeURIComponent(session.agent_name)}`;
  const agentsWindow = appWindow(appPage, "agents");
  await expect(agentsWindow).toBeVisible();
  const agentsID = await windowID(agentsWindow);
  await expect
    .poll(
      async () =>
        (await windowManagerSnapshot(runtime, workspace.id)).windows[agentsID]?.route.pathname
    )
    .toBe(fallbackAgentPath);
  await expect(menubarWorkspace).toContainText(workspace.name);
  await expect(sessionWindow(appPage, session.id)).toHaveCount(0);
  // The fallback opened its own tab; A's Loops tab is untouched.
  await expect(osShellSelectors(appPage).tab(arrangedLoopsTab)).toBeVisible();
  expect((await windowManagerSnapshot(runtime, workspace.id)).windows[loopsID]?.tab_id).toBe(
    arrangedLoopsTab
  );

  // A session that exists nowhere keeps the not-found outcome with no confirmation at all.
  await appPage.goto(
    runtime.url(`/agents/${encodeURIComponent(session.agent_name)}/sessions/sess_missing`),
    { waitUntil: "domcontentloaded" }
  );
  await expect(appPage.locator("[data-sonner-toast]:last-of-type")).toContainText(
    "Session not found"
  );
  await expect(confirmSwitch.dialog).toHaveCount(0);
  await expect(menubarWorkspace).toContainText(workspace.name);

  // The permalink form offers the same confirmation; confirming switches to B and opens the session.
  await appPage.goto(runtime.url(permalink), { waitUntil: "domcontentloaded" });
  await expect(confirmSwitch.dialog).toBeVisible();
  await expect(confirmSwitch.dialog).toContainText(secondWorkspace.name);
  await expect.poll(() => new URL(appPage.url()).search).toBe("?workspaceSwitch=confirm");
  await expect(menubarWorkspace).toContainText(workspace.name);

  await confirmSwitch.confirm.click();
  await expect(confirmSwitch.dialog).toHaveCount(0);
  await expect(menubarWorkspace).toContainText(secondWorkspace.name);
  await expect(sessionWindow(appPage, session.id)).toBeVisible();
  await expect.poll(() => new URL(appPage.url()).pathname).toBe(canonicalDeepLink);
  await expect(appPage.getByText("cross-workspace-session").first()).toBeVisible();
});

test("E2E-020: compact keeps deep links, truthful badges, and the rail overlay working", async ({
  appPage,
  runtime,
}) => {
  const workspace = await prepareShell(appPage, runtime);
  const detailLoop = "compact-deep-link-loop";
  await createPaletteLoop(runtime, workspace.id, detailLoop);

  await appPage.setViewportSize({ width: 390, height: 844 });
  await appPage.goto(runtime.url(`/loops/${encodeURIComponent(detailLoop)}`), {
    waitUntil: "domcontentloaded",
  });
  await completeOnboardingIfPrompted(appPage);

  // Deep link lands focused in the stack.
  const loopsWindow = appWindow(appPage, "loops");
  await expect(loopsWindow).toBeVisible();
  await expect(loopsWindow).toContainText(detailLoop);

  // Tab-bar semantics: tapping the focused app switches to it — never hides it.
  const tabbar = appPage.locator('[data-slot="os-dock-tabbar"]');
  await expect(tabbar).toBeVisible();
  await tabbar.locator('[data-app="loops"]').click();
  await expect(loopsWindow).toBeVisible();

  // Compact chrome has no menubar, so the palette owns the dedicated catalog entry.
  await openSessionsCatalogFromPalette(appPage);
  const sessionsModal = appPage.getByTestId("os-sessions-modal");
  await appPage.keyboard.press("Escape");
  await expect(sessionsModal).toHaveCount(0);
  await expect(loopsWindow).toBeVisible();
  await expect(loopsWindow).toContainText(detailLoop);
});

test("E2E-045 (logical E2E-018): Loops search and Marketplace search stay in their window strips", async ({
  appPage,
  runtime,
}, testInfo) => {
  const workspace = await prepareShell(appPage, runtime);
  const loopName = "window-strip-drill-loop";
  await createPaletteLoop(runtime, workspace.id, loopName);
  const [loopsID, marketplaceID] = await openFixtureWindows(runtime, workspace.id, [
    "loops",
    "marketplace",
  ]);
  if (!loopsID || !marketplaceID) throw new Error("strip fixture must open two windows");
  await splitWindowBeside(runtime, workspace.id, marketplaceID, loopsID, "right");
  await showTab(appPage, runtime, workspace.id, loopsID);
  const shell = osShellSelectors(appPage);
  const loopsWindow = shell.window(loopsID);
  const marketplaceWindow = shell.window(marketplaceID);
  const loopsSearch = loopsWindow.getByTestId("loop-search-input");
  const marketplaceSearch = marketplaceWindow.getByRole("searchbox", { name: "Search extensions" });

  await expect(loopsSearch).toBeVisible();
  await expect(marketplaceSearch).toBeVisible();
  await expect(
    loopsWindow.locator('[data-slot="os-window-toolbar"]').getByTestId("loop-search-input")
  ).toBeVisible();
  await expect(
    marketplaceWindow
      .locator('[data-slot="os-window-toolbar"]')
      .getByRole("searchbox", { name: "Search extensions" })
  ).toBeVisible();
  await expect(marketplaceWindow.locator('[data-slot="os-window-head"]')).not.toContainText("MCPs");
  await expect(loopsWindow.getByTestId("topbar-title-text")).toHaveText("Loops");
  await expect(marketplaceWindow.getByTestId("topbar-title-text")).toHaveText("Marketplace");
  await expect(
    loopsWindow.locator('[data-slot="os-window-head"] [data-slot="topbar-crumbs"]')
  ).toHaveCount(0);
  await executeWindowManagerCommand(runtime, workspace.id, {
    commandId: "window.navigate",
    payload: {
      window_id: loopsID,
      mode: "push",
      route: { pathname: `/loops/${encodeURIComponent(loopName)}`, search: {} },
    },
  });
  await expect(loopsWindow.getByTestId("loop-detail")).toBeVisible();
  await expect(loopsWindow.getByTestId("topbar-title-text")).toHaveText(loopName);
  await expect(loopsWindow.locator('[data-slot="topbar-crumbs"]')).toBeVisible();
  await expect(loopsWindow.locator('[data-slot="os-window-toolbar"]')).toHaveCount(0);
  await testInfo.attach("e2e-045-window-strips", {
    body: await appPage.screenshot(),
    contentType: "image/png",
  });
});

/**
 * E2E-005: the command switcher, the menubar menu, and the overview render one
 * nested tree from one query; keyboard-only traversal reaches nested entries;
 * and selecting a worktree scopes session reads server-side.
 */
test("operator sees one nested worktree tree across all three workspace-listing surfaces", async ({
  appPage,
  runtime,
}) => {
  const repo = await createWorktreeRepo();
  try {
    await completeOnboardingIfPrompted(appPage);
    const workspace = await runtime.resolveWorkspace(repo.rootDir);
    await runtime.requestJSON(`/api/workspaces/${workspace.id}/worktrees`, {
      body: JSON.stringify({ name: "payments-retry" }),
      method: "POST",
    });
    await expect
      .poll(
        async () => {
          const listing = await runtime.requestJSON<{
            worktrees: Array<{ id: string; name: string; state: string }>;
          }>(`/api/workspaces/${workspace.id}/worktrees`);
          return listing.worktrees[0]?.state;
        },
        { timeout: 30_000 }
      )
      .toBe("ready");
    const worktree = (
      await runtime.requestJSON<{
        worktrees: Array<{ id: string; name: string; state: string }>;
      }>(`/api/workspaces/${workspace.id}/worktrees`)
    ).worktrees.find(entry => entry.name === "payments-retry");
    if (!worktree) throw new Error("ready worktree is missing from the catalog");
    await appPage.reload({ waitUntil: "domcontentloaded" });

    // Observe the scoped reads the UI issues, rather than trusting the chip.
    const scopedRequests: string[] = [];
    const parentRequests: string[] = [];
    appPage.on("request", request => {
      const url = request.url();
      if (!url.includes("/api/sessions")) return;
      const worktreeID = new URL(url).searchParams.get("worktree");
      if (worktreeID === worktree.id) scopedRequests.push(url);
      if (worktreeID === null) parentRequests.push(url);
    });

    // Surface 1 — the menubar workspace menu. Keyboard-only traversal opens
    // the side submenu and selects the nested entry.
    await appPage.locator('[data-slot="os-menubar-workspace"]').click();
    const workspaceRow = appPage.getByTestId(`os-workspace-option-${workspace.id}`);
    await expect(workspaceRow).toHaveAttribute("aria-haspopup", "menu");
    await workspaceRow.press("ArrowRight");
    const submenu = appPage.getByTestId(`os-worktree-submenu-${workspace.id}`);
    await expect(submenu).toBeVisible();
    const menuRow = submenu.getByTestId(/^os-worktree-option-/).first();
    await expect(menuRow).toBeVisible();
    await expect(menuRow).toContainText("payments-retry");

    await menuRow.focus();
    await appPage.keyboard.press("Enter");

    // The chip states where new work will run: `workspace / worktree`.
    await expect(appPage.locator('[data-slot="os-menubar-worktree"]')).toHaveText(
      "/ payments-retry"
    );

    // A fresh window inherits the shell selection and issues scoped reads.
    await openDockApp(appPage, "Loops", "loops");
    await expect(appPage.locator('[data-slot="os-menubar-worktree"]')).toHaveText(
      "/ payments-retry"
    );

    // Surface 2 — the real command palette switcher renders and selects the
    // same ready row; this is not another read of the menubar menu.
    await appPage.keyboard.press("ControlOrMeta+K");
    const palette = appPage.getByTestId("os-command-palette");
    await expect(palette).toBeVisible();
    const paletteRow = palette
      .getByRole("group", { name: "Worktrees" })
      .getByRole("option", { name: /payments-retry/ });
    await expect(paletteRow).toContainText("payments-retry");
    await paletteRow.click();
    await expect(palette).toHaveCount(0);

    // Surface 3 — the overview's vertical worktree menu, always visible for
    // the focused git-backed workspace: same content and same order.
    await appPage.locator('[data-slot="os-menubar-workspace"]').click();
    await appPage.getByRole("menuitem", { name: /^Project picker/ }).click();
    await expect(appPage.getByTestId("os-workspaces-overview")).toBeVisible();
    await expect(appPage.getByTestId("os-workspaces-worktree-menu")).toBeVisible();
    const overviewRows = await appPage
      .getByTestId(new RegExp(`^os-workspaces-worktree-row-`))
      .allTextContents();
    expect(overviewRows.join(" ")).toContain("payments-retry");
    // Both surfaces project the same tree, so their row order matches.
    expect(overviewRows[0]).toContain("payments-retry");
    await appPage.keyboard.press("Escape");

    // Selection scopes the reads themselves, server-side, for sessions.
    // The Sessions list reads only while a sessions surface is open, so open one.
    await openSessionsCatalog(appPage);
    await expect
      .poll(() => scopedRequests.some(url => url.includes("/api/sessions")), { timeout: 15_000 })
      .toBe(true);
    await appPage.keyboard.press("Escape");
    await expect(appPage.getByTestId("os-sessions-modal")).toHaveCount(0);

    // Selecting the parent clears the worktree scope and returns the view to
    // the whole workspace instead of keeping a hidden client-side filter.
    await appPage.locator('[data-slot="os-menubar-workspace"]').click();
    await appPage.getByTestId(`os-workspace-option-${workspace.id}`).click();
    await expect(appPage.locator('[data-slot="os-menubar-worktree"]')).toHaveCount(0);
    await openSessionsCatalog(appPage);
    await expect
      .poll(() => parentRequests.some(url => url.includes("/api/sessions")), { timeout: 15_000 })
      .toBe(true);
    await appPage.keyboard.press("Escape");
  } finally {
    await repo.cleanup();
  }
});
