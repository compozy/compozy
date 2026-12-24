import type { Locator, Page } from "@playwright/test";

import {
  desktopRuntime,
  focusProduct,
  openAgentConversation,
  prepareBrowserAgents,
  waitForDesktopPages,
} from "./browser-agents";
import { openDesktopPage, showDesktopPage } from "./browser-guest";
import type { DesktopInstance } from "./fixtures";
import { completeOnboarding, ensureProjectWorkspaceID } from "./helpers";
import type {
  BrowserAgent,
  BrowserAgentRuntime,
  BrowserTestSite,
} from "../../../web/e2e/fixtures/browser-agent";
import { appWindow } from "../../../web/e2e/fixtures/os-navigation";

export const shopper = "browser-shopper";
export const reviewer = "browser-reviewer";
/** Native input needs an app that has the focus. */
export const foreground = { COMPOZY_DESKTOP_E2E_FOREGROUND: "1" };

/** The pages of one workspace, in the Browser window of the app. */
export async function openWorkspacePages(
  desktop: DesktopInstance,
  site: Pick<BrowserTestSite, "url">,
  ...pathnames: string[]
): Promise<{
  browser: Locator;
  product: Page;
  runtime: BrowserAgentRuntime;
  workspaceId: string;
  pages: string[];
}> {
  const product = await desktop.product();
  await completeOnboarding(product);
  const workspaceId = await ensureProjectWorkspaceID(desktop, product);
  const runtime = desktopRuntime(desktop, product);
  await waitForDesktopPages(runtime);
  const pages: string[] = [];
  for (const pathname of pathnames)
    pages.push(await openDesktopPage(runtime, site, workspaceId, pathname));
  await product.goto(runtime.url(`/browser/${pages[0]}`), { waitUntil: "domcontentloaded" });
  await focusProduct(desktop, product);
  return { browser: appWindow(product, "browser"), product, runtime, workspaceId, pages };
}

/**
 * A conversation whose Browser has one page of the operator, and the subagent that shares it. The
 * subagent goes to `agents` at once, so the caller closes it also after a failure.
 */
export async function openSessionPage(
  launchDesktop: (options: {
    environment: NodeJS.ProcessEnv;
    prepare: (context: { home: string }) => Promise<void>;
  }) => Promise<DesktopInstance>,
  { site, agents }: { site: BrowserTestSite; agents: BrowserAgent[] },
  pathname: string
) {
  const desktop = await launchDesktop({
    environment: foreground,
    prepare: ({ home }) => prepareBrowserAgents(home, shopper, reviewer),
  });
  const opened = await openAgentConversation(desktop, shopper, reviewer);
  agents.push(opened.subagent);
  const { browser, conversation, product, runtime, sessionId, workspaceId } = opened;
  const tabId = await openDesktopPage(runtime, site, workspaceId, pathname, sessionId);
  await focusProduct(desktop, product);
  await conversation.getByRole("button", { name: /^Browser, 1 tab/ }).click();
  const page = await showDesktopPage(product, browser, tabId, pathname);
  return { ...opened, desktop, page, tabId };
}
