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

/**
 * A page of the operator that the app hosts. It has no guest until the operator selects it, so the
 * open needs no window.
 */
export async function openDesktopPage(
  runtime: BrowserAgentRuntime,
  site: BrowserTestSite,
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

/** Gives one page the native keyboard, as a click on it does. */
async function focusPage(desktop: DesktopInstance, contentsId: number): Promise<void> {
  await expect
    .poll(() =>
      desktop.app.evaluate(async ({ webContents }, id) => {
        const page = webContents.fromId(id);
        if (!page) throw new Error("The page has no contents.");
        // Electron gives a guest the focus only through its element.
        await page.hostWebContents?.executeJavaScript(`(() => {
          const guests = [...document.querySelectorAll("webview")];
          guests.find(guest => guest.getWebContentsId() === ${id})?.focus();
        })()`);
        if (!page.isFocused()) page.focus();
        return page.isFocused();
      }, contentsId)
    )
    .toBe(true);
}

interface ClickOptions {
  button?: "left" | "middle" | "right";
  modifiers?: Modifier[];
  clickCount?: number;
}

/**
 * Clicks the center of an element with native input, which the app gets before the page. A click
 * from a script is not a click of the operator. Returns the point in the page.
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
      const point: { x: number; y: number } = await page.executeJavaScript(`(() => {
        const box = document.querySelector(${JSON.stringify(click.selector)}).getBoundingClientRect();
        return { x: Math.round(box.x + box.width / 2), y: Math.round(box.y + box.height / 2) };
      })()`);
      const { button, modifiers } = click;
      page.sendInputEvent({ type: "mouseMove", ...point, modifiers });
      for (let clickCount = 1; clickCount <= click.clickCount; clickCount++) {
        page.sendInputEvent({ type: "mouseDown", ...point, button, modifiers, clickCount });
        page.sendInputEvent({ type: "mouseUp", ...point, button, modifiers, clickCount });
      }
      return point;
    },
    { contentsId, selector, button, modifiers, clickCount }
  );
}

/** Presses one key with modifiers in a page that has the native keyboard. */
export async function pressInPage(
  desktop: DesktopInstance,
  contentsId: number,
  keyCode: string,
  modifiers: Modifier[] = [primaryModifier]
): Promise<void> {
  await focusPage(desktop, contentsId);
  await desktop.app.evaluate(
    ({ webContents }, press) => {
      const page = webContents.fromId(press.contentsId);
      const { keyCode, modifiers } = press;
      page?.sendInputEvent({ type: "keyDown", keyCode, modifiers });
      page?.sendInputEvent({ type: "keyUp", keyCode, modifiers });
    },
    { contentsId, keyCode, modifiers }
  );
}
