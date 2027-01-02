import {
  appWindow,
  destinationPalette,
  menubarCommandItem,
  openAppWindow as openDockApp,
  openCommandPalette,
  paletteDomainRow,
  paletteEmptyState,
  paletteRow,
  paletteRowReason,
  sessionWindow,
  switchWorkspace,
  windowID,
} from "../fixtures/os-navigation";
import {
  browserClientId,
  browserLifecycleAgent,
  executeWindowManagerCommand,
  openFixtureWindows,
  osShellRuntimeOptions,
  splitWindowBeside,
  windowManagerClient,
  windowManagerSnapshot,
} from "../fixtures/os-shell-wm";
import {
  addSecondWorkspace,
  createNamedSession,
  createPaletteLoop,
  createShellAutomationJob,
  openMenu,
  openSessionsCatalog,
  openSessionsCatalogFromPalette,
  prepareProjectShell,
  prepareShell,
} from "../fixtures/os-shell-helpers";
import { sessionLifecycleSelectors } from "../fixtures/selectors";
import { expect, test } from "../fixtures/test";
import { completeOnboardingIfPrompted } from "../fixtures/workspace";
import {
  settingsUpdateApplyingFixture,
  settingsUpdateBothAvailableFixture,
} from "@/systems/settings/mocks/settings-update-fixture";
import { humanizeAgentSlug } from "@compozy/client-core/identity";
import { createDeferred } from "@/test/event-recorder";

test.use({ runtimeOptions: osShellRuntimeOptions });

test("The compact palette opens Sessions at 320 px in both languages", async ({
  appPage,
  runtime,
}) => {
  await prepareShell(appPage, runtime);
  await appPage.setViewportSize({ width: 320, height: 800 });
  await openSessionsCatalogFromPalette(appPage);
  await appPage.keyboard.press("Escape");
  await expect(appPage.getByTestId("os-sessions-modal")).toHaveCount(0);

  await appPage.evaluate(() => localStorage.setItem("compozy.locale", "pt-BR"));
  await appPage.reload({ waitUntil: "domcontentloaded" });
  await expect(appPage.getByTestId("os-desktop")).toBeVisible();
  await openSessionsCatalogFromPalette(appPage, "pt-BR");
});

test("E2E-008: palette stays global while RuntimeSelector owns scoped ⌘J", async ({
  appPage,
  runtime,
}) => {
  const workspace = await prepareShell(appPage, runtime);
  const session = await createNamedSession(runtime, workspace.id, "Palette target");

  await appPage.keyboard.press("ControlOrMeta+K");
  const palette = appPage.getByTestId("os-command-palette");
  await expect(palette).toBeVisible();
  const search = palette.getByPlaceholder("Search apps, sessions, messages, and actions…");
  await search.fill("terminal");
  await paletteRow(palette, "app.open.terminal").click();
  await expect(appWindow(appPage, "terminal")).toBeVisible();
  await expect(palette).toHaveCount(0);
  await expect(appPage.locator('[data-slot="dialog-overlay"]')).toHaveCount(0);

  await appPage.keyboard.press("ControlOrMeta+K");
  await search.fill("Palette target");
  await expect(palette.getByTestId(`os-palette-session-${session.id}`)).toBeVisible();
  await search.press("Enter");
  const sessionWin = sessionWindow(appPage, session.id);
  await expect(sessionWin).toBeVisible();
  await expect(palette).toHaveCount(0);
  const composer = sessionWin.getByRole("textbox", { name: "Session prompt" });
  await expect(composer).toBeVisible();
  await composer.focus();
  await appPage.keyboard.press("ControlOrMeta+K");
  await expect(palette).toBeVisible();
  await appPage.keyboard.press("Escape");
  await expect(palette).toHaveCount(0);

  await appPage.goto(runtime.url(`/agents/${browserLifecycleAgent}`), {
    waitUntil: "domcontentloaded",
  });
  const runtimeTrigger = appPage
    .getByTestId("agent-setup-model")
    .getByTestId("agent-setup-model-select");
  await expect(runtimeTrigger).toBeEnabled();
  await runtimeTrigger.focus();
  await appPage.keyboard.press("ControlOrMeta+J");
  await expect(appPage.getByTestId("runtime-selector-popup")).toBeVisible();
});

test("Herdr E2E-016: ⌘E lands on a session while the shared chords keep their rules", async ({
  appPage,
  runtime,
}) => {
  const workspace = await prepareShell(appPage, runtime);
  const target = await createNamedSession(runtime, workspace.id, "Palette view target");
  await createNamedSession(runtime, workspace.id, "Palette view neighbour");

  // ⌘E deep-opens the palette inside the Sessions view.
  await appPage.keyboard.press("ControlOrMeta+E");
  const palette = appPage.getByTestId("os-command-palette");
  await expect(palette).toBeVisible();
  await expect(palette).toHaveAttribute("data-palette-view", "sessions");
  await expect(palette.getByTestId("os-palette-back")).toBeVisible();

  // Every session here is idle, so there is no state to choose from.
  await expect(palette.getByTestId(/^os-palette-session-view-/)).toHaveCount(2);
  await expect(palette.getByTestId(/^os-palette-session-filter-/)).toHaveCount(0);

  // Typing narrows, ⏎ lands on the session window and closes the palette.
  const search = palette.getByPlaceholder("Search titles and messages…");
  await search.fill("Palette view target");
  await expect(palette.getByTestId(/^os-palette-session-view-/)).toHaveCount(1);
  await search.press("Enter");
  const sessionWin = sessionWindow(appPage, target.id);
  await expect(sessionWin).toBeVisible();
  await expect(palette).toHaveCount(0);

  // Closing the window and activating the row again restores it (US-030.EC-4).
  await sessionWin.getByRole("button", { name: "Close window" }).click();
  await expect(sessionWin).toHaveCount(0);
  await appPage.keyboard.press("ControlOrMeta+E");
  await palette.getByTestId(`os-palette-session-view-${target.id}`).click();
  await expect(sessionWindow(appPage, target.id)).toBeVisible();

  // Activating the session from the palette puts the caret in its composer (#1876). Inside a text
  // control the shell keymap leaves ⌘B to the editor as Bold (`isNativeTextChord` in
  // shortcut-eligibility.ts), so leave the editable to put the shell chord under test.
  const composer = sessionWindow(appPage, target.id).getByRole("textbox", {
    name: "Session prompt",
  });
  await expect(composer).toBeFocused();
  await composer.blur();
  await expect(composer).not.toBeFocused();

  // ⌘B toggles the sessions sidebar outside editables.
  const sidebar = appPage.getByTestId("session-sidebar");
  await expect(sidebar).toBeVisible();
  const sidebarVisible = await sidebar.isVisible();
  await appPage.keyboard.press("ControlOrMeta+B");
  await expect(sidebar).toBeVisible({ visible: !sidebarVisible });

  // `?` opens the cheatsheet outside editables and types normally inside one.
  await appPage.keyboard.press("Shift+Slash");
  const cheatsheet = appPage.getByTestId("os-shortcuts-dialog");
  await expect(cheatsheet).toBeVisible();
  await appPage.keyboard.press("Escape");
  await expect(cheatsheet).toHaveCount(0);

  await composer.focus();
  await appPage.keyboard.press("?");
  await expect(composer).toHaveText("?");
  await expect(appPage.getByTestId("os-shortcuts-dialog")).toHaveCount(0);

  // ⌘K still fires from inside an editable after the keymap migration.
  await appPage.keyboard.press("ControlOrMeta+K");
  await expect(palette).toBeVisible();
  await expect(palette).not.toHaveAttribute("data-palette-view", "sessions");
  await appPage.keyboard.press("ControlOrMeta+K");
  await expect(appPage.getByTestId("os-palette-action-panel")).toBeVisible();
  await appPage.keyboard.press("Escape");
  await expect(appPage.getByTestId("os-palette-action-panel")).toHaveCount(0);
  await appPage.keyboard.press("Escape");
  await expect(palette).toHaveCount(0);

  // Jump-to-attention no-ops calmly when nothing needs the operator.
  await appPage.keyboard.press("Control+Alt+KeyA");
  await expect(appPage.getByText("No session needs attention.")).toBeVisible();
});

test("Herdr E2E-019: palette views push, pop, and always reopen at the root", async ({
  appPage,
  runtime,
}) => {
  const workspace = await prepareShell(appPage, runtime);
  await createNamedSession(runtime, workspace.id, "Nested view session");

  await appPage.keyboard.press("ControlOrMeta+K");
  const palette = appPage.getByTestId("os-command-palette");
  await expect(palette).toBeVisible();
  await expect(palette.getByTestId("os-palette-back")).toHaveCount(0);

  // A root view entry pushes the view instead of closing the palette.
  await palette.getByPlaceholder("Search apps, sessions, messages, and actions…").fill("Sessions");
  await paletteRow(palette, "palette.view.sessions").click();
  await expect(palette).toHaveAttribute("data-palette-view", "sessions");
  await expect(palette.getByTestId("os-palette-back")).toBeVisible();
  await expect(paletteRow(palette, "palette.view.sessions")).toHaveCount(0);

  // ⌫ edits the query while it has text, and pops only once it is empty.
  const search = palette.getByPlaceholder("Search titles and messages…");
  await search.fill("nested");
  await search.press("Backspace");
  await expect(search).toHaveValue("neste");
  await expect(palette).toHaveAttribute("data-palette-view", "sessions");
  await search.fill("");
  await search.press("Backspace");
  await expect(palette.getByTestId("os-palette-back")).toHaveCount(0);
  await palette.getByPlaceholder("Search apps, sessions, messages, and actions…").fill("Sessions");
  await expect(paletteRow(palette, "palette.view.sessions")).toBeVisible();

  // Dismiss closes the whole stack, and reopening starts at the root.
  await paletteRow(palette, "palette.view.sessions").click();
  await expect(palette).toHaveAttribute("data-palette-view", "sessions");
  await appPage.keyboard.press("Escape");
  await expect(palette).toHaveCount(0);

  await appPage.keyboard.press("ControlOrMeta+K");
  await expect(palette).toBeVisible();
  await expect(palette.getByTestId("os-palette-back")).toHaveCount(0);
  await palette.getByPlaceholder("Search apps, sessions, messages, and actions…").fill("Sessions");
  await expect(paletteRow(palette, "palette.view.sessions")).toBeVisible();
});

test("Command palette E2E-005 / ENG-131: Tasks and Scheduler are absent and a loop row opens its detail route", async ({
  appPage,
  runtime,
}) => {
  const workspace = await prepareShell(appPage, runtime);
  const loopName = "palette-direct-loop";
  // The first root search caches every domain catalog. Seed the loop before
  // opening the palette because runtime API writes do not invalidate that cache.
  await createPaletteLoop(runtime, workspace.id, loopName);

  await test.step("E2E-005: Command palette omits Tasks and Scheduler while Loops view works", async () => {
    const palette = await openCommandPalette(appPage);
    const rootSearch = palette.getByPlaceholder("Search apps, sessions, messages, and actions…");
    await rootSearch.fill("Tasks");
    await expect(paletteRow(palette, "palette.view.tasks")).toHaveCount(0);
    await expect(paletteRow(palette, "app.open.tasks")).toHaveCount(0);
    await rootSearch.fill("Scheduler");
    await expect(paletteRow(palette, "app.open.scheduler")).toHaveCount(0);
    await expect(palette.locator('[data-testid*="scheduler"]')).toHaveCount(0);

    await rootSearch.fill("Loops");
    await paletteRow(palette, "palette.view.loops").click();
    await expect(palette).toHaveAttribute("data-palette-view", "loops");
    await expect(paletteDomainRow(palette, `loop:${workspace.id}:${loopName}`)).toBeVisible();
    await appPage.keyboard.press("Escape");
    await expect(palette).toHaveCount(0);
  });

  await test.step("Command palette ENG-131: a loop row opens its detail route", async () => {
    const palette = await openCommandPalette(appPage);
    const search = palette.getByPlaceholder("Search apps, sessions, messages, and actions…");
    await search.fill(loopName);
    const loopRow = palette.getByTestId(`os-palette-domain-row-loop:${workspace.id}:${loopName}`);
    await expect(loopRow).toBeVisible();
    await loopRow.click();

    const loops = appWindow(appPage, "loops");
    await expect(loops).toBeVisible();
    await expect
      .poll(async () => {
        const snapshot = await windowManagerSnapshot(runtime, workspace.id);
        return Object.values(snapshot.windows).find(window => window.app === "loops")?.route
          .pathname;
      })
      .toBe(`/loops/${encodeURIComponent(loopName)}`);
    await expect(loops.getByTestId("loop-detail")).toBeVisible();
  });
});

test("E2E-024: an Automations confirm stays scoped while a session remains interactive", async ({
  appPage,
  runtime,
}) => {
  const workspace = await prepareShell(appPage, runtime);
  await switchWorkspace(appPage, workspace.id, workspace.name);
  await expect(appPage.getByRole("button", { name: /^Desktop 1 of 1:/ })).toBeEnabled();
  const session = await createNamedSession(runtime, workspace.id, "Scoped modal session");
  const job = await createShellAutomationJob(runtime, "window-scoped-deletion");

  await openSessionsCatalog(appPage);
  const sessionsModal = appPage.getByTestId("os-sessions-modal");
  await sessionsModal.getByTestId(`os-sessions-modal-session-${session.id}`).first().click();
  await expect(sessionsModal).toHaveCount(0);
  const sessionWin = sessionWindow(appPage, session.id);
  const sessionWindowID = await windowID(sessionWin);
  const composer = sessionWin.getByRole("textbox", { name: "Session prompt" });
  await composer.fill("observe primary stream");
  await composer.press("Enter");
  await expect(sessionWin.getByTestId("chat-view")).toContainText("Primary stream is warming up.");

  await appPage.goto(runtime.url(`/automations/jobs/${encodeURIComponent(job.id)}`), {
    waitUntil: "domcontentloaded",
  });
  const automationsWindow = appWindow(appPage, "automations");
  const automationsWindowID = await windowID(automationsWindow);
  await expect(automationsWindow.getByTestId("automation-detail-panel")).toBeVisible();
  // The session joins the Automations tab as the right half of a split.
  await splitWindowBeside(runtime, workspace.id, sessionWindowID, automationsWindowID, "right");
  await expect(automationsWindow).toBeVisible();
  await expect(sessionWin).toBeVisible();

  await automationsWindow.getByTestId("automation-detail-overflow").click();
  await appPage.getByTestId("automation-delete-btn").click();
  const dialog = automationsWindow
    .locator('[data-slot="os-window-overlays"]')
    .getByTestId("automation-delete-dialog");
  await expect(dialog).toBeVisible();
  await expect(
    sessionWin.locator('[data-slot="os-window-overlays"]').getByTestId("automation-delete-dialog")
  ).toHaveCount(0);

  await composer.fill("session remains interactive while Automations confirms");
  await expect(composer).toHaveText("session remains interactive while Automations confirms");

  await dialog.getByTestId("automation-delete-confirm-typing").fill(job.name);
  const deleteResponsePromise = appPage.waitForResponse(response => {
    return (
      response.request().method() === "DELETE" &&
      new URL(response.url()).pathname === `/api/automation/jobs/${encodeURIComponent(job.id)}`
    );
  });
  await dialog.getByTestId("confirm-delete-automation-btn").click();
  expect((await deleteResponsePromise).ok()).toBe(true);
  await expect(dialog).toHaveCount(0);
  await expect(sessionWin).toBeVisible();
  await expect(composer).toHaveText("session remains interactive while Automations confirms");
});

test("E2E-022: menubar traverses five menus and operates workspaces, sessions, Desktops, shortcuts, About, and settings", async ({
  appPage,
  runtime,
}) => {
  const workspace = await prepareProjectShell(appPage, runtime);
  const secondWorkspace = await addSecondWorkspace(runtime, workspace.id);
  await switchWorkspace(appPage, secondWorkspace.id, secondWorkspace.name);

  await openMenu(appPage, "Session");
  await appPage.getByRole("menuitem", { name: /^New session/ }).click();
  const createDialog = appPage.getByTestId("session-create-dialog");
  await expect(createDialog).toBeVisible();
  await createDialog.getByTestId("session-create-mode-advanced").click();
  await createDialog.getByTestId("session-create-agent-select").click();
  await appPage.getByTestId(`agent-command-item-${browserLifecycleAgent}`).click();
  await expect(createDialog.getByTestId("session-create-agent-select")).toContainText(
    humanizeAgentSlug(browserLifecycleAgent)
  );
  const createResponsePromise = appPage.waitForResponse(
    response =>
      response.request().method() === "POST" && new URL(response.url()).pathname === "/api/sessions"
  );
  await createDialog.getByTestId("session-create-submit").click();
  const createResponse = await createResponsePromise;
  expect(createResponse.ok()).toBeTruthy();
  const createPayload = (await createResponse.json()) as { session?: { id?: string } };
  const createdSessionId = createPayload.session?.id ?? "";
  expect(createdSessionId).not.toBe("");
  await expect
    .poll(() => new URL(appPage.url()).pathname)
    .toBe(
      `/agents/${encodeURIComponent(browserLifecycleAgent)}/sessions/${encodeURIComponent(createdSessionId)}`
    );
  await expect(sessionWindow(appPage, createdSessionId)).toBeVisible();
  await expect(appPage.locator('[data-slot="os-menubar-workspace"]')).toContainText(
    secondWorkspace.name
  );

  // One menubar: arrow keys traverse it and hovering a sibling switches menus.
  await openMenu(appPage, "Session");
  await appPage.keyboard.press("ArrowRight");
  await expect(appPage.getByTestId("os-menu-go")).toBeVisible();
  await appPage.getByRole("menuitem", { name: "Help", exact: true }).hover();
  await expect(appPage.getByTestId("os-menu-help")).toBeVisible();
  await expect(appPage.getByTestId("os-menu-go")).toHaveCount(0);
  await appPage.keyboard.press("Escape");

  await openMenu(appPage, "Window");
  await appPage.getByRole("menuitem", { name: /^All desktops/ }).click();
  const desktops = appPage.locator('[data-slot="desktops-overview"]');
  await expect(desktops).toBeVisible();
  await expect(desktops.getByRole("heading", { name: "Desktops" })).toBeVisible();
  await expect(desktops.getByRole("button", { name: "Current desktop Desktop 1" })).toBeVisible();
  await appPage.keyboard.press("Escape");

  await openMenu(appPage, "Go");
  await appPage.getByRole("menuitem", { name: /^Project picker/ }).click();
  const workspaces = appPage.getByTestId("os-workspaces-overview");
  await expect(workspaces).toBeVisible();
  // Command-Tab strip: tiles are listbox options; current carries the check.
  await expect(
    workspaces.getByRole("option", {
      name: `${secondWorkspace.name} (current)`,
    })
  ).toBeVisible();
  await expect(workspaces.getByRole("option", { name: workspace.name, exact: true })).toBeVisible();
  await expect(workspaces.getByTestId("os-workspaces-caption")).toContainText(secondWorkspace.name);
  await appPage.keyboard.press("Escape");
  await expect(workspaces).toHaveCount(0);
  // ⇧⌘O is the registered workspace picker chord.
  await appPage.keyboard.press("ControlOrMeta+Shift+O");
  await expect(workspaces).toBeVisible();
  // The picker owns the keyboard: a desktop chord does not run behind it, its own chord closes it.
  await appPage.keyboard.press("ControlOrMeta+Shift+D");
  await expect(workspaces).toBeVisible();
  await expect(desktops).toHaveCount(0);
  await appPage.keyboard.press("ControlOrMeta+Shift+O");
  await expect(workspaces).toHaveCount(0);
  await appPage.keyboard.press("ControlOrMeta+Shift+D");
  await expect(desktops).toBeVisible();
  await appPage.keyboard.press("Escape");

  await openMenu(appPage, "Help");
  await appPage.getByRole("menuitem", { name: /^Keyboard shortcuts/ }).click();
  const shortcuts = appPage.getByTestId("os-shortcuts-dialog");
  await expect(shortcuts).toBeVisible();
  // Every registry action is listed, bound or not.
  await expect(shortcuts.getByTestId("os-shortcut-row-window.close")).toContainText(/[⌘⌃]W/u);
  await expect(shortcuts.getByTestId("os-shortcut-row-workspace.picker")).toContainText(/[⌘⌃]⇧O/u);
  await expect(shortcuts.getByTestId("os-shortcut-row-window.tile.top")).toBeVisible();
  await appPage.keyboard.press("Escape");
  await expect(shortcuts).toHaveCount(0);

  await openMenu(appPage, "CompozyOS");
  await appPage.getByRole("menuitem", { name: /^About CompozyOS/ }).click();
  const about = appPage.getByTestId("os-about-dialog");
  await expect(about).toBeVisible();
  await expect(about.getByTestId("os-about-row-version")).not.toBeEmpty();
  await about.getByRole("button", { name: "Technical details" }).click();
  await expect(about.getByTestId("os-about-row-pid")).not.toBeEmpty();
  await appPage.keyboard.press("Escape");
  await expect(about).toHaveCount(0);

  await appPage.getByRole("button", { name: "Settings" }).click();
  await expect(appWindow(appPage, "settings")).toBeVisible();
});

test("E2E-038 (logical E2E-014): palette Go to tab crosses desktops by opaque identity", async ({
  appPage,
  runtime,
}) => {
  const workspace = await prepareShell(appPage, runtime);
  const [loopsID, agentsID, duplicateAgentsID] = await openFixtureWindows(runtime, workspace.id, [
    "loops",
    "agents",
    "agents",
  ]);
  if (!loopsID || !agentsID || !duplicateAgentsID) {
    throw new Error("palette fixture must create duplicate tab labels");
  }
  const created = await executeWindowManagerCommand(runtime, workspace.id, {
    commandId: "desktop.create",
    payload: { desktop_id: "", name: "Tab destination" },
  });
  const destination = created.snapshot.desktops.find(desktop => desktop.id !== "desktop-default");
  if (!destination) throw new Error("fixture must create a second desktop");
  await executeWindowManagerCommand(runtime, workspace.id, {
    commandId: "window.move",
    payload: {
      window_id: agentsID,
      destination_desktop_id: destination.id,
      placement: "tab",
      move_group: false,
    },
  });
  await executeWindowManagerCommand(runtime, workspace.id, {
    commandId: "window.move",
    payload: {
      window_id: duplicateAgentsID,
      destination_desktop_id: destination.id,
      placement: "tab",
      move_group: false,
    },
  });
  const firstClientID = await browserClientId(appPage);
  await executeWindowManagerCommand(
    runtime,
    workspace.id,
    { commandId: "window.focus", payload: { window_id: loopsID, direction: "" } },
    firstClientID
  );

  await appPage.keyboard.press("ControlOrMeta+K");
  const palette = appPage.getByTestId("os-command-palette");
  await expect(palette).toBeVisible();
  await palette.getByPlaceholder("Search apps, sessions, messages, and actions…").fill("Agents");
  const agentsRow = palette.getByTestId(`os-palette-tab-${agentsID}`);
  const duplicateAgentsRow = palette.getByTestId(`os-palette-tab-${duplicateAgentsID}`);
  await expect(agentsRow).toContainText("Agents");
  await expect(agentsRow).toContainText("Tab destination");
  await expect(duplicateAgentsRow).toContainText("Agents");
  await expect(duplicateAgentsRow).toContainText("Tab destination");
  await palette.getByTestId(`os-palette-tab-${agentsID}`).click();
  await expect
    .poll(
      async () =>
        (await windowManagerClient(runtime, workspace.id, firstClientID)).active_desktop_id
    )
    .toBe(destination.id);
  await expect
    .poll(
      async () =>
        (await windowManagerClient(runtime, workspace.id, firstClientID)).focused_window_id
    )
    .toBe(agentsID);
});

// Presence across update states belongs to menubar-update-indicator.test.tsx.
// This journey owns the real shell wiring: one activation of the menubar pill,
// by keyboard or pointer, opens the restart dialog, and its immediate button
// applies every eligible target without a Settings detour.
test("E2E-021 / E2E-022: the menubar Update pill opens the restart dialog by keyboard or pointer and updates CompozyOS", async ({
  appPage,
  runtime,
}) => {
  await completeOnboardingIfPrompted(sessionLifecycleSelectors(appPage));

  let updatePayload: unknown = settingsUpdateBothAvailableFixture;
  const applyRequests: string[][] = [];
  const keyboardApply = createDeferred<void>();
  const pointerApply = createDeferred<void>();
  await appPage.route("**/api/settings/update", async route => {
    await route.fulfill({ json: updatePayload });
  });
  await appPage.route("**/api/settings/update/apply", async route => {
    const body = route.request().postDataJSON() as { targets: string[] };
    const count = applyRequests.push(body.targets);
    if (count === 1) keyboardApply.resolve();
    if (count === 2) pointerApply.resolve();
    // Apply only acknowledges acquisition; the GET above becomes the progress feed.
    updatePayload = settingsUpdateApplyingFixture;
    await route.fulfill({
      json: {
        targets: body.targets,
        status: "accepted",
        operation_id: "op-e2e-menubar",
        message: "Started the requested updates.",
        holder: null,
      },
    });
  });

  await appPage.goto(runtime.url("/"), { waitUntil: "domcontentloaded" });
  await expect(appPage.getByTestId("os-desktop")).toBeVisible({ timeout: 20_000 });

  const indicator = appPage.getByTestId("os-menubar-update");
  await expect(indicator).toHaveText("Update", { timeout: 20_000 });

  // Keyboard: focus without a pointer, then activate.
  await indicator.focus();
  await expect(indicator).toBeFocused();
  await appPage.keyboard.press("Enter");
  const updateNow = appPage.getByTestId("restart-dialog-now");
  await updateNow.press("Enter");
  await keyboardApply.promise;
  expect(applyRequests).toEqual([["runtime", "app"]]);
  await expect(indicator).toHaveAttribute("data-state", "updating", { timeout: 20_000 });
  await expect(indicator).toBeDisabled();
  // The dialog is the only step: Settings never opens.
  await expect(appWindow(appPage, "settings")).toHaveCount(0);

  // Pointer: a fresh offer applies the same way.
  updatePayload = settingsUpdateBothAvailableFixture;
  await expect(indicator).toHaveAttribute("data-state", "available", { timeout: 20_000 });
  await indicator.click();
  await updateNow.click();
  await pointerApply.promise;
  expect(applyRequests).toHaveLength(2);
  expect(applyRequests[1]).toEqual(["runtime", "app"]);
  await expect(appWindow(appPage, "settings")).toHaveCount(0);
});

test("E2E-015: destination mode offers only eligible targets and exits clean when none are", async ({
  appPage,
  runtime,
}) => {
  await prepareShell(appPage, runtime);

  // ⌘T opens an empty tab and hands the palette its destination intent.
  await appPage.keyboard.press("ControlOrMeta+KeyT");
  const destination = destinationPalette(appPage);
  await expect(destination).toBeVisible();
  await expect(destination.getByPlaceholder("Open in this tab…")).toBeVisible();

  // Only navigable targets are offered; shell operations are absent, not disabled.
  await destination.getByPlaceholder("Open in this tab…").fill("Loops");
  await expect(paletteRow(destination, "app.open.loops")).toBeVisible();
  await expect(paletteRow(destination, "window.close")).toHaveCount(0);

  await paletteRow(destination, "app.open.loops").click();
  await expect(appWindow(appPage, "loops")).toBeVisible();
  await expect(destination).toHaveCount(0);

  // Zero-eligible variant: an impossible query says so and Esc leaves cleanly.
  await appPage.keyboard.press("ControlOrMeta+KeyT");
  const reopened = destinationPalette(appPage);
  await expect(reopened).toBeVisible();
  await reopened.getByPlaceholder("Open in this tab…").fill("zzzzzzzz");
  await expect(paletteEmptyState(reopened)).toBeVisible();
  await appPage.keyboard.press("Escape");
  await expect(reopened).toHaveCount(0);
});

test("E2E-018: a cold daemon explains and refuses primary actions while exempt commands keep working", async ({
  appPage,
  runtime,
}) => {
  const workspace = await prepareShell(appPage, runtime);
  // A focused window for Close window to act on: a fresh desktop has no tabs (#1799).
  await openDockApp(appPage, "Loops", "loops");
  const palette = await openCommandPalette(appPage);
  await expect(paletteRow(palette, "window.close")).toBeEnabled();

  // Pinning through the palette invalidates its catalog after the public
  // mutation succeeds. Aborting that read proves the same query boundary used
  // when the daemon disappears, without substituting browser connectivity for
  // daemon reachability.
  await appPage.route("**/api/cmd-palette/commands*", route => route.abort());
  await palette
    .getByPlaceholder("Search apps, sessions, messages, and actions…")
    .fill("Close window");
  await appPage.keyboard.press("ControlOrMeta+KeyK");
  const pin = appPage.getByTestId("os-palette-action-meta.pin");
  await expect(pin).toHaveText("Pin");
  await pin.click();

  // The row remains keyboard-selectable because its meta-actions still work,
  // but the unavailable primary action is described and refused at the shared
  // dispatch seam without closing the palette or changing the window topology.
  const closeRow = paletteRow(palette, "window.close");
  await expect(paletteRowReason(palette, "window.close")).toHaveText(
    "CompozyOS isn't reachable right now"
  );
  await expect(closeRow).toHaveAccessibleDescription("CompozyOS isn't reachable right now");
  await palette.getByPlaceholder("Search apps, sessions, messages, and actions…").press("Home");
  await expect(closeRow).toHaveAttribute("data-selected", "true");
  await appPage.keyboard.press("Enter");
  await expect(appPage.locator("[data-sonner-toast]:last-of-type")).toContainText(
    "Close window — CompozyOS isn't reachable right now"
  );
  await expect(palette).toBeVisible();

  await appPage.keyboard.press("ControlOrMeta+KeyK");
  const unavailablePanel = appPage.getByTestId("os-palette-action-panel");
  await expect(unavailablePanel.getByTestId("os-palette-action-primary.run")).toHaveCount(0);
  await expect(unavailablePanel.getByTestId("os-palette-action-meta.pin")).toBeVisible();
  await expect(unavailablePanel.getByTestId("os-palette-action-reason")).toHaveText(
    "CompozyOS isn't reachable right now"
  );
  await appPage.keyboard.press("Escape");
  // Availability-exempt commands survive the reconnect (US-001.EC-1).
  await palette.getByPlaceholder("Search apps, sessions, messages, and actions…").fill("");
  const cheatsheet = paletteRow(palette, "shortcuts.cheatsheet");
  await expect(cheatsheet).toBeEnabled();
  await cheatsheet.click();
  await expect(appPage.getByTestId("os-shortcuts-dialog")).toBeVisible();
  await appPage.keyboard.press("Escape");

  await appPage.unroute("**/api/cmd-palette/commands*");
  await runtime.requestJSON(
    `/api/cmd-palette/pins/${encodeURIComponent("window.close")}?workspace=${encodeURIComponent(workspace.id)}`,
    { method: "DELETE" }
  );
  await appPage.reload({ waitUntil: "domcontentloaded" });
  await prepareShell(appPage, runtime);
  // Recovery replaces the transport failure with the live context: the reloaded shell focuses
  // its Loops window again, so Close window is available again.
  const reopened = await openCommandPalette(appPage);
  await expect(paletteRow(reopened, "window.close")).toBeEnabled();
  await expect(paletteRowReason(reopened, "window.close")).toHaveCount(0);
  await expect(paletteRow(reopened, "window.close")).toHaveAccessibleDescription("");
});

test("E2E-019 / E2E-017: menubar matches the palette and overlays unwind above the bell", async ({
  appPage,
  runtime,
}) => {
  await prepareShell(appPage, runtime);

  await test.step("E2E-019: menubar items project the same id, label, chord and reason as the palette row", async () => {
    const palette = await openCommandPalette(appPage);
    const paletteLabel = await paletteRow(palette, "window.close").innerText();
    await appPage.keyboard.press("Escape");

    await appPage.getByRole("menuitem", { name: "Window", exact: true }).click();
    const menuItem = menubarCommandItem(appPage, "window.close");
    await expect(menuItem).toBeVisible();
    // Same registry row, same words: BR-17 curates order only.
    expect(paletteLabel).toContain(await menuItem.innerText());
    await appPage.keyboard.press("Escape");
  });

  await test.step("E2E-017: palette unwinds above the bell one overlay at a time", async () => {
    await appPage.getByRole("button", { name: "Attention" }).click();
    await expect(appPage.getByTestId("os-bell-popover")).toBeVisible();

    await appPage.keyboard.press("ControlOrMeta+K");
    await expect(appPage.getByTestId("os-command-palette")).toBeVisible();
    await expect(appPage.getByTestId("os-bell-popover")).toHaveCount(0);

    await appPage.keyboard.press("Escape");
    await expect(appPage.getByTestId("os-command-palette")).toHaveCount(0);
    await appPage.keyboard.press("Escape");
    await expect
      .poll(() =>
        appPage.getByTestId("os-desktop").evaluate(node => node.contains(document.activeElement))
      )
      .toBe(true);
  });
});
