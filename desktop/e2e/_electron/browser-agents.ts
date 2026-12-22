import { appendFile } from "node:fs/promises";
import { join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

import { expect, type Page } from "@playwright/test";

import type { DesktopInstance } from "./fixtures";
import { installMockAgents } from "./mock-agents";
import {
  browserAgentFixturePath,
  browserFixtureAgent,
  type BrowserAgentRuntime,
} from "../../../web/e2e/fixtures/browser-agent";
import { provisionChromium } from "../../../web/e2e/fixtures/runtime-chromium";

const repositoryRoot = resolve(fileURLToPath(new URL(".", import.meta.url)), "../../..");

/** Prepares a home with Chromium and with one agent for each name. Each agent has one session. */
export async function prepareBrowserAgents(home: string, ...names: string[]): Promise<void> {
  await installMockAgents(
    home,
    browserAgentFixturePath,
    names.map(name => ({ name, fixtureAgent: browserFixtureAgent }))
  );
  const chromium = await provisionChromium(repositoryRoot);
  await appendFile(
    join(home, "config.toml"),
    `[browser]\nexecutable_path = ${JSON.stringify(chromium)}\n`
  );
}

/** The daemon of the desktop app, for the fixtures that the web tests also use. */
export function desktopRuntime(desktop: DesktopInstance, product: Page): BrowserAgentRuntime {
  const url = (pathname: string) => new URL(pathname, product.url()).toString();
  return {
    paths: { homeDir: desktop.home },
    url,
    async requestJSON<T>(pathname: string, init?: RequestInit): Promise<T> {
      const response = await fetch(url(pathname), {
        ...init,
        headers: { "content-type": "application/json" },
      });
      if (!response.ok)
        throw new Error(`${pathname}: ${response.status} ${(await response.text()).trim()}`);
      return (await response.json()) as T;
    },
  };
}

/** Gives the product window the keyboard, as after a click of the operator on it. */
export async function focusProduct(desktop: DesktopInstance, product: Page): Promise<void> {
  const window = await desktop.app.browserWindow(product);
  await expect
    .poll(() =>
      window.evaluate((target: Electron.BrowserWindow) => {
        if (!target.isFocused()) target.focus();
        return target.isFocused();
      })
    )
    .toBe(true);
}

/**
 * Types each character into the web contents that has the native focus at that moment.
 * A page that takes the focus therefore also takes the characters, as with a real keyboard.
 */
export async function typeAtFocus(desktop: DesktopInstance, text: string): Promise<void> {
  await desktop.app.evaluate(async ({ webContents }, text) => {
    for (const keyCode of text) {
      const target = webContents.getFocusedWebContents();
      for (const type of ["keyDown", "char", "keyUp"] as const)
        target?.sendInputEvent({ type, keyCode });
      await new Promise(resolveDelay => setTimeout(resolveDelay, 20));
    }
  }, text);
}

/** Covers the product window with an opaque native window. It does not take the focus. */
export async function coverProduct(
  desktop: DesktopInstance,
  product: Page
): Promise<{ remove(): Promise<void> }> {
  const window = await desktop.app.browserWindow(product);
  const bounds = await window.evaluate((target: Electron.BrowserWindow) => target.getBounds());
  const id = await desktop.app.evaluate(({ BrowserWindow }, area) => {
    const cover = new BrowserWindow({
      ...area,
      frame: false,
      focusable: false,
      hasShadow: false,
      roundedCorners: false,
      show: false,
      backgroundColor: "#445566",
    });
    cover.setAlwaysOnTop(true, "floating");
    cover.showInactive();
    return cover.id;
  }, bounds);
  return {
    remove: async () => {
      await desktop.app.evaluate(({ BrowserWindow }, cover) => {
        BrowserWindow.fromId(cover)?.destroy();
      }, id);
    },
  };
}
