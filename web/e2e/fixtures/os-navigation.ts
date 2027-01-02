import { expect, type Locator, type Page } from "@playwright/test";

/**
 * Shared OS window-shell navigation helpers.
 *
 * The current shell has no persistent sidebar: a user opens each app through the
 * Dock rail (or the rail foot for Settings) and every interaction is scoped to the owning
 * OS window. Every window lives in a tab of its desktop's tab bar; a window is on
 * screen when its tab is active and no collapsed split hides it (`data-shown`).
 * Runtime window IDs are opaque; app and instance selectors come from the
 * authority-backed attributes rendered on each window surface. These helpers
 * mirror the proven patterns from `os-shell.spec.ts` so every spec shares one
 * navigation authority instead of re-implementing dock clicks.
 */

/** Locate the shown window for an app without reconstructing its opaque window ID. */
export function appWindow(page: Page, app: string): Locator {
  return page.locator(`[data-slot="os-window-surface"][data-app="${app}"][data-shown]`);
}

/**
 * Open an OS app window from the Dock and return its window locator.
 *
 * `title` is the control's accessible name (the app title, e.g. `"Loops"`); `app`
 * is the lowercase app identity (e.g. `"loops"`). Settings opens from the rail
 * foot — or the compact tab bar's trailing foot, the same control.
 */
export async function openAppWindow(page: Page, title: string, app: string): Promise<Locator> {
  const launcher =
    app === "settings"
      ? page.locator('[data-slot="os-rail-settings"]:visible')
      : page
          .locator('[data-slot="os-dock"]:visible, [data-slot="os-dock-tabbar"]:visible')
          .getByRole("button", { name: title });
  if (app === "settings") {
    await expect(page.locator('[data-slot="os-menubar-command"]')).toHaveAttribute(
      "aria-keyshortcuts",
      /^(?:Meta|Control)\+/u
    );
  }
  await launcher.click();
  const win = appWindow(page, app);
  await expect(win).toBeVisible();
  return win;
}

/** Locate an already-open app window, or open it without toggling a focused window closed. */
export async function ensureAppWindow(page: Page, title: string, app: string): Promise<Locator> {
  const win = appWindow(page, app);
  if (!(await win.isVisible())) {
    return await openAppWindow(page, title, app);
  }
  return win;
}

/**
 * Locator for an open session window. The session ID is the authority's
 * `instance_key`, not the window ID; this remains unambiguous when multiple
 * session windows are mounted.
 */
export function sessionWindow(page: Page, sessionId: string): Locator {
  return page.locator(
    `[data-slot="os-window-surface"][data-app="session"][data-instance-key="${sessionId}"]`
  );
}

/** The session list of a session window, opened when it is closed. */
export async function sessionSidebar(session: Locator): Promise<Locator> {
  const sidebar = session.getByTestId("session-sidebar");
  await expect(sidebar).toBeAttached();
  if ((await sidebar.getAttribute("data-state")) === "closed") {
    await session.getByRole("button", { name: "Open sessions sidebar" }).click();
  }
  await expect(sidebar).toHaveAttribute("data-state", "open");
  return sidebar;
}

/**
 * Locate the window surface that owns `win` (itself, or the nearest enclosing surface); the
 * surface carries `data-focused` and `data-shown`.
 */
export function windowPane(win: Locator): Locator {
  return win.locator("xpath=ancestor-or-self::*[@data-slot='os-window-surface'][1]");
}

/** Read the authority-issued opaque ID carried by a rendered window surface. */
export async function windowID(win: Locator): Promise<string> {
  const testID = await win.getAttribute("data-testid");
  const prefix = "os-window-";
  if (!testID?.startsWith(prefix) || testID.length === prefix.length) {
    throw new Error("window surface must expose its opaque ID");
  }
  return testID.slice(prefix.length);
}

/**
 * Close one app window the way an operator would. A window alone in its tab
 * closes through that tab's close button; a split member closes from its own
 * window head, which leaves the rest of the split in place.
 */
export async function closeAppWindow(page: Page, win: Locator): Promise<void> {
  // The close button is the tab button's sibling inside the tab plate, not its child.
  const plate = page
    .getByTestId("os-tab-bar")
    .locator('[data-slot="os-tab"]')
    .filter({ has: page.locator(`[role="tab"][data-lead-window-id="${await windowID(win)}"]`) });
  const close = plate.locator('[data-slot="os-tab-close"]');
  const inSplit = (await win.locator("xpath=ancestor::*[@data-slot='os-split'][1]").count()) > 0;
  if (!inSplit && (await close.count()) > 0) {
    await plate.hover();
    await close.click();
  } else {
    await win.getByRole("button", { name: "Close window" }).click();
  }
  await expect(win).toBeHidden();
}

function escapeAttributeValue(value: string): string {
  return value.replaceAll("\\", "\\\\").replaceAll('"', '\\"');
}

async function authorityWindow(page: Page, win: Locator): Promise<Locator> {
  const [app, instanceKey] = await Promise.all([
    win.getAttribute("data-app"),
    win.getAttribute("data-instance-key"),
  ]);
  if (!app) {
    throw new Error("window surface must expose its authority identity");
  }
  const appSelector = `[data-slot="os-window-surface"][data-app="${escapeAttributeValue(app)}"]`;
  if (instanceKey === null) {
    // A keyless window has no authority identity besides its opaque ID. Pin
    // it so the target never resolves to a sibling of the same app (keyed or
    // merely visible), and keeps matching if a retarget assigns it a key
    // (an id-less Terminal adopting a PTY) while the palette opens.
    return page.locator(
      `${appSelector}[data-testid="os-window-${escapeAttributeValue(await windowID(win))}"]`
    );
  }
  return page.locator(`${appSelector}[data-instance-key="${escapeAttributeValue(instanceKey)}"]`);
}

/** Focus an obscured window through the user-facing palette's exact tab identity. */
export async function focusWindowThroughPalette(page: Page, win: Locator): Promise<void> {
  if ((await windowPane(win).getAttribute("data-focused")) !== null && (await win.isVisible())) {
    return;
  }
  const target = await authorityWindow(page, win);
  const label = (
    await win.getByRole("heading", { level: 1, includeHidden: true }).textContent()
  )?.trim();
  if (!label) throw new Error("window surface must expose a title before palette activation");
  await page.keyboard.press("ControlOrMeta+K");
  const palette = page.getByTestId("os-command-palette");
  await expect(palette).toBeVisible();
  // Opening the palette can reconcile and rematerialize a keyed window. Resolve
  // its opaque identity only after that transition through its stable
  // app/instance identity, so the tab row and surface share the same authority
  // snapshot. A keyless target is already pinned to its opaque ID.
  await expect(target).toBeAttached();
  const id = await windowID(target);
  await palette.getByPlaceholder("Search apps, sessions, messages, and actions…").fill(label);
  await palette.getByTestId(`os-palette-tab-${id}`).click();
  await expect(target).toBeVisible();
  await expect(windowPane(target)).toHaveAttribute("data-focused", "");
}

/** Switch the active workspace and prove the menubar committed the selection. */
export async function switchWorkspace(
  page: Page,
  workspaceId: string,
  workspaceName: string
): Promise<void> {
  const workspaceControl = page.locator('[data-slot="os-menubar-workspace"]');
  await workspaceControl.click();
  const option = page.getByTestId(`os-workspace-option-${workspaceId}`);
  if (!(await option.isVisible().catch(() => false))) {
    await page.keyboard.press("Escape");
    await page.reload({ waitUntil: "domcontentloaded" });
    await expect(page.getByTestId("os-desktop")).toBeVisible();
    await workspaceControl.click();
  }
  await expect(option).toBeVisible();
  await expect(option).toContainText(workspaceName);
  await option.click();
  await expect(workspaceControl).toContainText(workspaceName);
}

/** Focus the User destination (work outside any project) from the menubar switcher. */
export async function focusUserScope(page: Page): Promise<void> {
  await setGlobalScope(page, false);
  const workspaceControl = page.locator('[data-slot="os-menubar-workspace"]');
  await workspaceControl.click();
  await page.getByTestId("os-destination-user").click();
  await expect(workspaceControl).toContainText("User");
}

/** Turn Global scope on or off from the menubar globe toggle. */
export async function setGlobalScope(page: Page, on: boolean): Promise<void> {
  const toggle = page.getByTestId("os-global-scope-toggle");
  await expect(toggle).toBeVisible();
  const pressed = (await toggle.getAttribute("aria-pressed")) === "true";
  if (pressed !== on) {
    await toggle.click();
  }
  await expect(toggle).toHaveAttribute("aria-pressed", on ? "true" : "false");
}

/** The window's topbar title element (also carries `data-testid="topbar-title-text"`). */
export function windowTitle(win: Locator): Locator {
  return win.locator('[data-slot="topbar-title"]');
}

/* ── Command palette ──────────────────────────────────────────────────────
 * Every row is a projection of the daemon registry, so specs address rows by
 * command id rather than by the component that used to hand-write them. These
 * helpers are the one place that knows the palette's DOM contract.
 */

export function commandPalette(page: Page): Locator {
  return page.getByTestId("os-command-palette");
}

/** Opens ⌘K and waits for the overlay; the palette must not block on the daemon. */
export async function openCommandPalette(page: Page): Promise<Locator> {
  const palette = commandPalette(page);
  await expect(page.locator('[data-slot="os-menubar-command"]')).toHaveAttribute(
    "aria-keyshortcuts",
    /^(?:Meta|Control)\+/u
  );
  await page.keyboard.press("ControlOrMeta+KeyK");
  await expect(palette).toBeVisible();
  return palette;
}

/** Opens the dedicated Sessions catalog through its current public menu command. */
export async function openSessionsCatalog(page: Page): Promise<Locator> {
  await page.getByRole("menuitem", { name: "Session", exact: true }).click();
  await expect(page.getByTestId("os-menu-session")).toBeVisible();
  await page.getByTestId("os-menubar-command-shell.sessions.toggle").click();
  const catalog = page.getByTestId("os-sessions-modal");
  await expect(catalog).toBeVisible();
  return catalog;
}

/** One command row, addressed by its registry id. */
export function paletteRow(palette: Locator, commandId: string): Locator {
  return palette.getByTestId(`os-palette-command-${commandId}`);
}

/** The verbatim runtime reason a disabled row carries (BR-8). */
export function paletteRowReason(palette: Locator, commandId: string): Locator {
  return paletteRow(palette, commandId).locator('[data-slot="os-palette-reason"]');
}

/** A capped group's exact "showing N of M" note; silent truncation is forbidden. */
export function paletteOverflowNote(palette: Locator, section: string): Locator {
  return palette.getByTestId(`os-palette-overflow-${section.toLowerCase()}`);
}

/** The palette while it is picking the surface a new tab becomes (US-036). */
export function destinationPalette(page: Page): Locator {
  return page.locator('[data-testid="os-command-palette"][data-destination]');
}

/** The palette's own empty state — including the zero-eligible destination copy. */
export function paletteEmptyState(palette: Locator): Locator {
  return palette.getByTestId("os-palette-empty");
}

/** The active pushed palette view, regardless of its List/Detail/Form/Grid body. */
export function paletteView(page: Page, viewId: string): Locator {
  return page.locator(`[data-testid="os-command-palette"][data-palette-view="${viewId}"]`);
}

/** One built-in domain row addressed by the normalized domain key. */
export function paletteDomainRow(palette: Locator, key: string): Locator {
  return palette.getByTestId(`os-palette-domain-${key.replaceAll(":", "-")}`);
}

/** One truthful domain filter, including filters whose current count is zero. */
export function paletteDomainFilter(palette: Locator, filter: string): Locator {
  return palette.getByTestId(`os-palette-domain-filter-${filter}`);
}

/** One tile in a Grid view. */
export function paletteGridTile(palette: Locator, tileId: string): Locator {
  return palette.getByTestId(`palette-grid-tile-${tileId}`);
}

/** A menubar item projected from the registry, addressed by command id. */
export function menubarCommandItem(page: Page, commandId: string): Locator {
  return page.getByTestId(`os-menubar-command-${commandId}`);
}
