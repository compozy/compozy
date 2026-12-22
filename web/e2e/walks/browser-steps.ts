import { execFile } from "node:child_process";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { promisify } from "node:util";

import type { Locator, Page } from "@playwright/test";

import { browserPageOnScreen, browserStripTab, clickBrowserRow } from "../fixtures/browser-agent";
import { appWindow } from "../fixtures/os-navigation";
import { restartRetiredKnowledgeWindowRuntime } from "../fixtures/retired-knowledge-window";
import type { BrowserRuntime } from "../fixtures/runtime";
import { stopRegisteredDaemon } from "../fixtures/runtime-process";
import { completeOnboardingIfPrompted, ensureProjectWorkspace } from "../fixtures/workspace";
import { expect } from "./walk";

const execFileAsync = promisify(execFile);
export const repoRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "../../..");

/** The part of a tab that the walks compare. */
export interface WireTab {
  tab_id: string;
  home_session_id: string;
  group: { key: string; label: string; color: number; order: number };
  position: number;
  pinned: boolean;
  life: number;
  state: string;
  url: string;
  title: string;
  zoom?: number;
  color_scheme?: string;
  viewport: { mode: string; width: number; height: number };
  loading?: boolean;
  control: { owner: string };
}

export function launchPaths(runtime: BrowserRuntime) {
  if (!runtime.paths) throw new Error("A Browser walk requires a launch-mode runtime.");
  return runtime.paths;
}

export async function openProject(page: Page, runtime: BrowserRuntime): Promise<string> {
  await page.setViewportSize({ width: 1440, height: 900 });
  await ensureProjectWorkspace(page, runtime);
  return (await runtime.resolveWorkspace(launchPaths(runtime).workspaceDir)).id;
}

/** The requests of a second client of the same operator. A list wakes no page. */
export function browserClient(runtime: BrowserRuntime, workspaceId: string) {
  const root = `/api/workspaces/${encodeURIComponent(workspaceId)}`;
  const list = async (query: Record<string, string> = {}) => {
    const search = new URLSearchParams(query).toString();
    const { tabs } = await runtime.requestJSON<{ tabs: WireTab[] | null }>(
      `${root}/browsers${search && `?${search}`}`
    );
    return tabs ?? [];
  };
  const find = async (tabId: string) => (await list()).find(tab => tab.tab_id === tabId);
  return {
    list,
    find,
    /** With a session, the page is in the Browser of that session. */
    open: async (url: string, options: Record<string, unknown> = {}) =>
      (
        await runtime.requestJSON<{ tab_id: string }>(`${root}/browsers`, {
          method: "POST",
          body: JSON.stringify({ url, ...options }),
        })
      ).tab_id,
    close: async (tabId: string) => {
      const tab = await find(tabId);
      if (!tab) throw new Error(`The page ${tabId} is not open.`);
      await runtime.requestJSON(`${root}/browsers/${tabId}?life=${tab.life}`, { method: "DELETE" });
    },
    session: (sessionId: string, action: string, init: RequestInit = { method: "POST" }) =>
      runtime.requestJSON(`${root}/sessions/${encodeURIComponent(sessionId)}${action}`, init),
  };
}

export type BrowserClient = ReturnType<typeof browserClient>;

/** Changes the Browser settings of this isolated runtime and returns the previous ones. */
export async function setBrowserSettings(
  runtime: BrowserRuntime,
  change: Record<string, unknown>
): Promise<Record<string, unknown>> {
  const { config } = await runtime.requestJSON<{
    config: Record<string, unknown> & { browser: Record<string, unknown> };
  }>("/api/settings/general");
  await runtime.requestJSON("/api/settings/general", {
    method: "PATCH",
    body: JSON.stringify({ config: { ...config, browser: { ...config.browser, ...change } } }),
  });
  return Object.fromEntries(Object.keys(change).map(key => [key, config.browser[key]]));
}

export async function stopDaemon(runtime: BrowserRuntime): Promise<void> {
  const { cliShim, homeDir, operatorHomeDir } = launchPaths(runtime);
  await stopRegisteredDaemon({ cliShim, homeDir, operatorHomeDir, repoRoot });
}

/** Stops the daemon and starts it again on the same home. The page must open CompozyOS again. */
export async function restartDaemon(page: Page, runtime: BrowserRuntime): Promise<void> {
  await page.goto("about:blank");
  await stopDaemon(runtime);
  await restartRetiredKnowledgeWindowRuntime(runtime);
}

/** `compozy <args> --json`, as the operator types it. */
export async function runCompozy<T>(runtime: BrowserRuntime, ...args: string[]): Promise<T> {
  const { cliShim, homeDir, operatorHomeDir } = launchPaths(runtime);
  const { stdout } = await execFileAsync(cliShim, [...args, "--json"], {
    env: { ...process.env, COMPOZY_HOME: homeDir, HOME: operatorHomeDir },
    maxBuffer: 10 * 1024 * 1024,
  });
  return JSON.parse(stdout) as T;
}

/** Follows the link to a page. */
export async function showPage(
  page: Page,
  runtime: BrowserRuntime,
  tabId: string
): Promise<Locator> {
  await page.goto(runtime.url(`/browser/${tabId}`), { waitUntil: "domcontentloaded" });
  await completeOnboardingIfPrompted(page);
  const browser = appWindow(page, "browser");
  await expect(stripTab(browser, tabId)).toHaveAttribute("aria-selected", "true");
  return browser;
}

export const stripTab = (browser: Locator, tabId: string) =>
  browserStripTab(browser, tabId).getByRole("tab");
export const stripTabs = (browser: Locator) => browser.locator('[data-slot="tab-strip-tab"]');
export const stripGroups = (browser: Locator) => browser.locator('[data-slot="tab-strip-group"]');
export const addressField = (browser: Locator) =>
  browser.getByRole("combobox", { name: "Address" });

/** The tab ids of the strip, in the order that the operator sees. */
export const stripOrder = (browser: Locator) =>
  stripTabs(browser).evaluateAll(tabs => tabs.map(tab => tab.getAttribute("data-tab-id")));

/** The color token of the group with this name. */
export const groupColor = (browser: Locator, name: string) =>
  stripGroups(browser)
    .filter({ has: browser.page().getByRole("button", { name: new RegExp(`^${name}, \\d+ tab`) }) })
    .evaluate(group => (group as HTMLElement).style.getPropertyValue("--tab-group"));

export async function selectPage(browser: Locator, tabId: string): Promise<void> {
  await stripTab(browser, tabId).click();
  await expect(stripTab(browser, tabId)).toHaveAttribute("aria-selected", "true");
}

export async function closeWithButton(browser: Locator, tabId: string): Promise<void> {
  const tab = browserStripTab(browser, tabId);
  await tab.hover();
  await tab.getByRole("button", { name: "Close tab" }).click();
}

export async function openStart(browser: Locator): Promise<void> {
  await browser.getByRole("button", { name: "New tab", exact: true }).click();
  await expect(addressField(browser)).toBeFocused();
}

/** The row of a page on Start. */
export const startRow = (browser: Locator, title: string) =>
  browser.getByRole("group", { name: title, exact: true });

/** The message that some pages could not close. */
export const closeNotice = (browser: Locator) =>
  browser.getByRole("status").filter({ hasText: "could not close." });
export const closeToast = (page: Page) =>
  page.locator("[data-sonner-toast]").filter({ hasText: /tab/i });

/** The picture of a page is on screen, so the image of the observation proves the page. */
export async function expectPicture(browser: Locator): Promise<void> {
  await expect(browser.getByLabel("Browser page", { exact: true })).toBeVisible();
  await expect(browser.getByText("Connecting…")).toHaveCount(0);
}

/**
 * Watches a page while an alert is open. The page can need 3 seconds to attach. After that, a
 * connection status on it is a lost stream. A lost stream shows its status only for a moment, so
 * one check at the end does not find it.
 */
export async function expectConnected(
  browser: Locator,
  status: RegExp,
  watchMs: number
): Promise<void> {
  const started = Date.now();
  const seen: number[] = [];
  while (Date.now() - started < watchMs) {
    const elapsed = Date.now() - started;
    if (elapsed > 3_000 && (await browser.getByText(status).count()) > 0) seen.push(elapsed);
    await browser.page().waitForTimeout(100);
  }
  expect(seen, "The times in ms with a connection status on the page").toEqual([]);
}

/** No question before the close, and no message after it. */
export async function expectQuiet(page: Page): Promise<void> {
  await expect(page.getByRole("dialog").or(page.getByRole("alertdialog"))).toHaveCount(0);
  await expect(closeToast(page)).toHaveCount(0);
  await expect(page.getByText("could not close.")).toHaveCount(0);
}

/** A row with a text field. The title gives its value, so a new load of the page removes it. */
export const noteField = `<input style="display:block;box-sizing:border-box;width:100%;height:20vh;border:0;font:32px sans-serif;text-align:center"
  oninput="document.title = 'Note ' + this.value">`;

/**
 * Selects the field in the first row, and types when the page has the keyboard. The first click
 * also takes control, which can change the size of the picture.
 */
export async function typeInPage(
  browser: Locator,
  client: BrowserClient,
  { tabId, color, text }: { tabId: string; color: string; text: string }
): Promise<void> {
  await clickBrowserRow(await browserPageOnScreen(browser, color), 0);
  await expect(browser.getByLabel("Browser keyboard input")).toBeFocused();
  await expect.poll(async () => (await client.find(tabId))?.control.owner ?? "").toMatch(/^human:/);
  await browserPageOnScreen(browser, color);
  await browser.page().keyboard.type(text);
}
