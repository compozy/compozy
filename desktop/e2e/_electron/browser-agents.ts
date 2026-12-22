import { appendFile } from "node:fs/promises";
import { join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

import { expect, type Page } from "@playwright/test";

import type { DesktopInstance } from "./fixtures";
import { completeOnboarding, ensureProjectWorkspaceID } from "./helpers";
import { installMockAgents } from "./mock-agents";
import {
  browserAgentFixturePath,
  browserFixtureAgent,
  sessionBrowser,
  startBrowserAgent,
  type BrowserAgentRuntime,
} from "../../../web/e2e/fixtures/browser-agent";
import { sessionWindow } from "../../../web/e2e/fixtures/os-navigation";
import { sessionWindowSelectors } from "../../../web/e2e/fixtures/selectors";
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

/** Waits until the daemon can host a page in the app. */
export async function waitForDesktopPages(runtime: BrowserAgentRuntime): Promise<void> {
  await expect
    .poll(
      async () =>
        (await runtime.requestJSON<{ desktop_bridge: boolean }>("/api/browser/engine"))
          .desktop_bridge
    )
    .toBe(true);
}

/**
 * Opens a quiet conversation of one agent, and starts the subagent that works for it. The caller
 * closes the subagent.
 */
export async function openAgentConversation(
  desktop: DesktopInstance,
  agentName: string,
  subagentName: string
) {
  const product = await desktop.product();
  await completeOnboarding(product);
  const workspaceId = await ensureProjectWorkspaceID(desktop, product);
  const runtime = desktopRuntime(desktop, product);
  const { session: parent } = await runtime.requestJSON<{ session: { id: string } }>(
    "/api/sessions",
    {
      method: "POST",
      body: JSON.stringify({
        agent_name: agentName,
        name: "Review the checkout",
        workspace: workspaceId,
      }),
    }
  );
  const subagent = await startBrowserAgent(product, runtime, workspaceId, subagentName, {
    name: "Checkout reviewer",
    parentSessionId: parent.id,
  });
  await product.goto(runtime.url(`/agents/${agentName}/sessions/${parent.id}`), {
    waitUntil: "domcontentloaded",
  });
  const conversation = sessionWindow(product, parent.id);
  await expect(conversation).toBeVisible();
  // Without the app, an agent page has another browser profile.
  await waitForDesktopPages(runtime);
  return {
    browser: sessionBrowser(product, workspaceId, parent.id),
    composer: sessionWindowSelectors(conversation, product).composerTextarea,
    conversation,
    product,
    runtime,
    sessionId: parent.id,
    subagent,
    workspaceId,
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
