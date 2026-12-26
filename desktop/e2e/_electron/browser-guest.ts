import { execFile } from "node:child_process";
import { promisify } from "node:util";

import { expect, type Locator, type Page } from "@playwright/test";

import type { DesktopInstance } from "./fixtures";
import {
  browserStripTab,
  type BrowserAgentRuntime,
  type BrowserTestSite,
} from "../../../web/e2e/fixtures/browser-agent";

type Modifier = "alt" | "control" | "meta" | "shift";

/** The modifier of the shell's commands on this system. */
export const primaryModifier: Modifier = process.platform === "darwin" ? "meta" : "control";

// macOS builds its key event from this code. The other systems need only a code that is not zero.
const macKeyCodes = { K: 40, T: 17, W: 13 };

/**
 * Presses a command of the shell as the keyboard does. The key goes to the page or the frame that
 * has the focus, and the app gets it first. The app never gets a key of `page.keyboard`, because
 * that key has no native code.
 */
export async function pressCommand(
  { desktop, product }: { desktop: DesktopInstance; product: Page },
  letter: keyof typeof macKeyCodes,
  { shift = false }: { shift?: boolean } = {}
): Promise<void> {
  // A synthetic Command+K can switch the active app on macOS. Send it to the focused frame.
  if (process.platform === "darwin" && letter === "K" && !shift) {
    const pid = desktop.app.process().pid;
    if (!pid) throw new Error("The desktop app has no process ID.");
    await promisify(execFile)("osascript", [
      "-e",
      `tell application "System Events"
        if (unix id of first application process whose frontmost is true) is not ${pid} then error "The desktop app is not active."
        keystroke "k" using command down
      end tell`,
    ]);
    return;
  }
  const cdp = await product.context().newCDPSession(product);
  const key = {
    code: `Key${letter}`,
    key: shift ? letter : letter.toLowerCase(),
    windowsVirtualKeyCode: letter.charCodeAt(0),
    nativeVirtualKeyCode: macKeyCodes[letter],
  };
  const modifiers = (primaryModifier === "meta" ? 4 : 2) + (shift ? 8 : 0);
  try {
    await cdp.send("Input.dispatchKeyEvent", { type: "rawKeyDown", modifiers, ...key });
    await cdp.send("Input.dispatchKeyEvent", { type: "keyUp", ...key });
  } finally {
    await cdp.detach();
  }
}

/**
 * A page of the operator that the app hosts. It has no guest until the operator selects it, so the
 * open needs no window.
 */
export async function openDesktopPage(
  runtime: BrowserAgentRuntime,
  site: Pick<BrowserTestSite, "url">,
  workspaceId: string,
  pathname: string,
  sessionId?: string
): Promise<string> {
  const { tab_id } = await runtime.requestJSON<{ tab_id: string }>(
    `/api/workspaces/${encodeURIComponent(workspaceId)}/browsers`,
    {
      method: "POST",
      body: JSON.stringify({
        url: site.url(pathname),
        session_id: sessionId,
        runtime: "desktop",
        background: true,
      }),
    }
  );
  return tab_id;
}

/** Selects a page in its strip, waits until the operator can use it, and returns its contents id. */
export async function showDesktopPage(
  product: Page,
  browser: Locator,
  tabId: string,
  pathname: string
): Promise<number> {
  const tab = browserStripTab(browser, tabId).getByRole("tab");
  await tab.click();
  await expect(tab).toHaveAttribute("aria-selected", "true");
  return desktopPageOnScreen(product, tabId, pathname);
}

/** Waits until the app shows this address in the page and accepts input for it. */
export async function desktopPageOnScreen(
  product: Page,
  tabId: string,
  pathname: string
): Promise<number> {
  const stage = product.locator(`[data-browser-guest="${tabId}"]`);
  const guest = stage.locator("webview");
  await expect(guest).toBeInViewport();
  await expect(stage).not.toHaveAttribute("inert");
  const state = () =>
    guest.evaluate(node =>
      (node as Electron.WebviewTag).executeJavaScript(
        "location.pathname + ' ' + document.readyState"
      )
    );
  await expect.poll(state).toBe(`${pathname} complete`);
  return guest.evaluate(node => (node as Electron.WebviewTag).getWebContentsId());
}

/**
 * Checks that the operator can see an element that covers a native page. The page is on the
 * document, so an element inside the window is always below it, also when Playwright can click it.
 */
export async function expectAbovePage(product: Page, tabId: string, element: Locator) {
  await expect(element).toBeVisible();
  const order = () =>
    element.evaluate((node, id) => {
      const layer = node.closest(`[data-browser-layer="${id}"]`);
      const stage = document.querySelector(`[data-browser-guest="${id}"]`);
      if (!layer || !stage) return "no layer";
      if (layer.parentElement !== stage.parentElement) return "other parents";
      const level = (part: Element) => Number.parseInt(getComputedStyle(part).zIndex, 10) || 0;
      return level(layer) > level(stage) ? "above" : "below";
    }, tabId);
  await expect.poll(order).toBe("above");
}

/** The id of the page that a Browser window shows. */
export async function shownPageId(browser: Locator): Promise<string> {
  const shown = browser
    .locator('[data-slot="tab-strip-tab"]')
    .filter({ has: browser.page().getByRole("tab", { selected: true }) });
  await expect(shown).toHaveCount(1);
  return (await shown.getAttribute("data-tab-id")) ?? "";
}

/** The native window of a pop-up that keeps the relation to its opener. */
export async function popupWindowContents(
  desktop: DesktopInstance,
  pathname: string
): Promise<number> {
  const find = () =>
    desktop.app.evaluate(({ BrowserWindow }, path) => {
      const popup = BrowserWindow.getAllWindows().find(({ webContents }) => {
        const url = webContents.getURL();
        return (
          URL.canParse(url) && new URL(url).pathname === path && !webContents.isLoadingMainFrame()
        );
      });
      return popup?.isVisible() ? popup.webContents.id : 0;
    }, pathname);
  await expect.poll(find).toBeGreaterThan(0);
  return find();
}

interface ClickOptions {
  button?: "left" | "middle" | "right";
  modifiers?: Modifier[];
  clickCount?: number;
}

/**
 * Clicks the center of an element with native input, which the app gets before the page. A click
 * from a script is not a click of the operator. The event goes to the main frame, and not to a
 * frame of another site. Returns the point in the area of the page, in pixels without zoom.
 * The page gets each modifier key first, because a mouse event of the app does not carry it.
 */
export async function clickPage(
  desktop: DesktopInstance,
  contentsId: number,
  selector: string,
  { button = "left", modifiers = [], clickCount = 1 }: ClickOptions = {}
): Promise<{ x: number; y: number }> {
  return desktop.app.evaluate(
    async ({ webContents }, click) => {
      const page = webContents.fromId(click.contentsId);
      if (!page) throw new Error("The page has no contents.");
      const center: { x: number; y: number } = await page.executeJavaScript(`(() => {
        const box = document.querySelector(${JSON.stringify(click.selector)}).getBoundingClientRect();
        return { x: box.x + box.width / 2, y: box.y + box.height / 2 };
      })()`);
      const zoom = page.getZoomFactor();
      const point = { x: Math.round(center.x * zoom), y: Math.round(center.y * zoom) };
      const { button, modifiers } = click;
      for (const keyCode of modifiers) page.sendInputEvent({ type: "keyDown", keyCode, modifiers });
      page.sendInputEvent({ type: "mouseMove", ...point, modifiers });
      for (let clickCount = 1; clickCount <= click.clickCount; clickCount++) {
        page.sendInputEvent({ type: "mouseDown", ...point, button, modifiers, clickCount });
        page.sendInputEvent({ type: "mouseUp", ...point, button, modifiers, clickCount });
      }
      for (const keyCode of modifiers) page.sendInputEvent({ type: "keyUp", keyCode });
      return point;
    },
    { contentsId, selector, button, modifiers, clickCount }
  );
}

/**
 * Drags a control of the shell sideways, also across a page. While a control holds the pointer,
 * Chromium sends each event of a real mouse to the shell. `page.mouse` finds a new target for each
 * event and ignores the capture, so its events go to the page below the pointer. The caller first
 * makes sure that the shell has the mouse at the start point.
 */
export async function dragInShell(
  desktop: DesktopInstance,
  product: Page,
  from: { x: number; y: number },
  distance: number
): Promise<void> {
  const window = await desktop.app.browserWindow(product);
  await window.evaluate(
    ({ webContents }: Electron.BrowserWindow, { from, distance }) => {
      const steps = 12;
      const end = { x: from.x + distance, y: from.y, button: "left" as const };
      const modifiers: Electron.InputEvent["modifiers"] = ["leftbuttondown"];
      webContents.sendInputEvent({
        type: "mouseDown",
        ...from,
        button: "left",
        modifiers,
        clickCount: 1,
      });
      for (let step = 1; step <= steps; step++) {
        const x = from.x + (distance * step) / steps;
        webContents.sendInputEvent({ type: "mouseMove", ...end, x, modifiers });
      }
      webContents.sendInputEvent({ type: "mouseUp", ...end, clickCount: 1 });
    },
    { from, distance }
  );
}

/**
 * Clicks an item of the page menu. The menu covers the page, and Chromium sends the mouse to the
 * page until the frame with the menu is on the screen. The item shows when the shell has the mouse.
 */
export async function choosePageMenuItem(item: Locator): Promise<void> {
  await expect(async () => {
    // Two points, because the item reacts to a move and not to the position.
    await item.hover({ position: { x: 8, y: 8 } });
    await item.hover();
    await expect(item).toHaveAttribute("data-highlighted", { timeout: 500 });
  }).toPass({ timeout: 10_000 });
  await item.click();
}

/** Samples the lower corner of the full guest viewport, away from page controls. */
export async function expectPageColor(product: Page, image: string, background: string) {
  const color = await product.evaluate(async data => {
    const bytes = Uint8Array.from(atob(data), character => character.charCodeAt(0));
    const frame = await createImageBitmap(new Blob([bytes], { type: "image/png" }));
    const context = new OffscreenCanvas(frame.width, frame.height).getContext("2d");
    context?.drawImage(frame, 0, 0);
    return Array.from(
      context?.getImageData(frame.width - 4, frame.height - 4, 1, 1).data.slice(0, 3) ?? []
    );
  }, image);
  const expected = [1, 3, 5].map(index => Number.parseInt(background.slice(index, index + 2), 16));
  expect(color).toHaveLength(3);
  for (const [index, part] of expected.entries())
    expect(Math.abs(part - (color[index] ?? 0))).toBeLessThan(12);
}
