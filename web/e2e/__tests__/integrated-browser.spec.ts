import { execFile } from "node:child_process";
import { X509Certificate } from "node:crypto";
import { readFile, writeFile } from "node:fs/promises";
import { setTimeout as delayResponse } from "node:timers/promises";
import { promisify } from "node:util";

import type { Locator, Page } from "@playwright/test";

import {
  browserAgentRuntimeOptions,
  browserPageOnScreen,
  browserRowPage,
  browserStripTab,
  clickBrowserRow,
  sessionBrowser,
  startBrowserAgent,
  startBrowserTestSite,
  toolOutput,
  type BrowserAgent,
  type BrowserAgentSession,
  type BrowserTestSite,
} from "../fixtures/browser-agent";
import {
  castTrace,
  installStreamTrace,
  lastPaintedPicture,
  setStreamConditions,
  streamTracePage,
  traceReferenceScroll,
  watchedPictures,
  watchStream,
  type StreamTraceReport,
} from "../fixtures/browser-stream-trace";
import { denyNextKeychainPrompt } from "../fixtures/login-import";
import {
  appWindow,
  closeAppWindow,
  openAppWindow,
  sessionWindow,
  windowID,
} from "../fixtures/os-navigation";
import {
  boxCenter,
  createNamedSessionForAgent,
  movePointer,
  startPointerDrag,
} from "../fixtures/os-shell-helpers";
import {
  nodeWindowIds,
  openFixtureWindows,
  showTab,
  splitWindowBeside,
  tabForWindow,
  windowManagerSnapshot,
} from "../fixtures/os-shell-wm";
import {
  legacyBrowserWindowId,
  restartRetiredKnowledgeWindowRuntime,
  seedLegacyBrowserWindows,
} from "../fixtures/retired-knowledge-window";
import type { BrowserRuntime } from "../fixtures/runtime";
import { sessionWindowSelectors, settingsOperatorSelectors } from "../fixtures/selectors";
import { expect, test } from "../fixtures/test";
import { completeOnboardingIfPrompted, ensureProjectWorkspace } from "../fixtures/workspace";
import { browserTabFixture } from "@/systems/browser/mocks/browser-wire-fixtures";
import { createDeferred } from "@/test/event-recorder";

const run = promisify(execFile);

test("the Browser window opens its start screen and links to Browser settings", async ({
  appPage,
  runtime,
}) => {
  await ensureProjectWorkspace(appPage, runtime);
  await appPage.goto(runtime.url("/browser"), { waitUntil: "domcontentloaded" });
  await completeOnboardingIfPrompted(appPage);
  const browser = appWindow(appPage, "browser");
  await expect(browser).toBeVisible({ timeout: 20_000 });
  await expect(browser.getByRole("combobox", { name: "Address" })).toBeEditable();
  await expect(browser.getByRole("button", { name: "Journal" })).toBeVisible();
  await browser.getByRole("button", { name: "Browser settings" }).click();

  const settings = appWindow(appPage, "settings");
  const { shell } = settingsOperatorSelectors(settings);
  await expect(shell.sectionActive("browser")).toBeVisible({ timeout: 20_000 });
  await shell.sectionLink("general").click();
  await expect(shell.sectionActive("general")).toBeVisible();
  await shell.sectionLink("browser").click();
  await expect.poll(() => new URL(appPage.url()).pathname).toBe("/settings/browser");
  await expect(shell.sectionActive("browser")).toBeVisible();
  await expect(settings.getByText("Chromium", { exact: true })).toBeVisible();
});

test.describe("Browser start and Journal", () => {
  test("returns to the address field from the Journal", async ({ appPage, runtime }) => {
    await ensureProjectWorkspace(appPage, runtime);
    await appPage.goto(runtime.url("/browser"), { waitUntil: "domcontentloaded" });
    await completeOnboardingIfPrompted(appPage);
    const browser = appWindow(appPage, "browser");
    await browser.getByRole("button", { name: "Journal", exact: true }).click();
    const search = appPage.getByPlaceholder("Search the journal");
    await search.fill("checkout");
    await appPage.getByRole("button", { name: "Clear filters", exact: true }).first().click();
    await expect(search).toHaveValue("");
    await browser
      .getByRole("navigation", { name: "Window path" })
      .getByRole("button", { name: "Browser", exact: true })
      .click();
    await expect(appPage.getByPlaceholder("Search or enter an address")).toBeEditable();
  });
});

// S5 owns the tab window, keyboard routing and page recovery.
test.describe("Browser tab window", () => {
  test("keeps the address editable and routes Find to the focused tab", async ({
    appPage,
    runtime,
  }) => {
    await ensureProjectWorkspace(appPage, runtime);
    let closes = 0;
    await appPage.route(/\/browsers\/brw_window(?:\?.*)?$/, route => {
      if (route.request().method() === "DELETE") {
        closes += 1;
        return route.fulfill({ json: { closed: true, tab_id: "brw_window" } });
      }
      if (closes)
        return route.fulfill({
          status: 404,
          json: {
            error: {
              code: "browser_tab_not_found",
              message: "Tab closed",
              reason: "closed_by_user",
            },
          },
        });
      return route.fulfill({
        json: browserTabFixture({
          viewer: { can_drive: true, driving: true, can_close: true },
          origin: { creator_kind: "human", background: false },
          state: "ready",
          tab_id: "brw_window",
          title: "Checkout",
          url: "https://shop.example/checkout",
          control: {
            owner: "human:operator",
            epoch: 1,
            devtools: false,
            draining: false,
            annotating: false,
          },
          viewport: { mode: "fill", width: 900, height: 600 },
        }),
      });
    });
    await appPage.goto(runtime.url("/browser/brw_window"), { waitUntil: "domcontentloaded" });
    await completeOnboardingIfPrompted(appPage);
    const pane = appWindow(appPage, "browser");
    const address = pane.getByRole("combobox", { name: "Address" });
    await expect(address).toBeEditable({ timeout: 20000 });
    await address.click();
    await appPage.keyboard.press("Control+l");
    await expect(address).toBeFocused();
    await appPage.keyboard.type("example.org");
    await expect(address).toHaveValue("example.org");
    await appPage.keyboard.press("Escape");
    await expect(address).toHaveValue("https://shop.example/checkout");
    await appPage.keyboard.press("Control+f");
    await expect(pane.getByLabel("Find on page")).toBeFocused();
    await appPage.keyboard.press("Escape");
    await expect(pane.getByLabel("Find on page")).toHaveCount(0);
    await appPage.keyboard.press("Control+w");
    await expect(address).toHaveCount(0);
    expect(closes).toBe(1);
    await appPage.goto(runtime.url("/browser"), { waitUntil: "domcontentloaded" });
    const start = appWindow(appPage, "browser");
    await expect(start.getByRole("combobox", { name: "Address" })).toBeVisible();
    await expect(start.getByText("Checkout", { exact: true })).toHaveCount(0);
  });
});

// These cases own the window of a session's Browser, with real agents, pages and layouts.
test.describe("Browser of a session", () => {
  const shopper = "browser-shopper";
  const reviewer = "browser-reviewer";
  const auditor = "browser-auditor";
  let site: BrowserTestSite;
  let agents: BrowserAgent[] = [];

  // The first page of a run also starts Chromium.
  test.describe.configure({ timeout: 180_000 });
  test.use({ runtimeOptions: browserAgentRuntimeOptions(shopper, reviewer, auditor) });
  test.beforeEach(async () => {
    agents = [];
    site = await startBrowserTestSite();
  });
  test.afterEach(async () => {
    await Promise.all(agents.map(agent => agent.close()));
    await site.close();
  });

  async function openProject(page: Page, runtime: BrowserRuntime): Promise<string> {
    await ensureProjectWorkspace(page, runtime);
    if (!runtime.paths) throw new Error("Browser agent E2E requires a launch-mode runtime.");
    return (await runtime.resolveWorkspace(runtime.paths.workspaceDir)).id;
  }

  async function startAgent(
    page: Page,
    runtime: BrowserRuntime,
    workspaceId: string,
    name: string,
    session?: BrowserAgentSession
  ): Promise<BrowserAgent> {
    const agent = await startBrowserAgent(page, runtime, workspaceId, name, session);
    agents.push(agent);
    return agent;
  }

  /** A quiet conversation on screen, and the page that its subagent has open. */
  async function openReviewedSession(page: Page, runtime: BrowserRuntime, pathname: string) {
    await page.setViewportSize({ width: 1440, height: 900 });
    const workspaceId = await openProject(page, runtime);
    const parent = await createNamedSessionForAgent(
      runtime,
      workspaceId,
      "Review the checkout",
      shopper
    );
    const subagent = await startAgent(page, runtime, workspaceId, reviewer, {
      name: "Checkout reviewer",
      parentSessionId: parent.id,
    });
    const url = site.url(pathname);
    const tabId = await subagent.open(url);
    await page.goto(runtime.url(`/agents/${shopper}/sessions/${parent.id}`), {
      waitUntil: "domcontentloaded",
    });
    const conversation = sessionWindow(page, parent.id);
    await expect(conversation).toBeVisible({ timeout: 20_000 });
    return {
      browser: sessionBrowser(page, workspaceId, parent.id),
      conversation,
      subagent,
      tabId,
      url,
      workspaceId,
    };
  }

  async function browserWindows(runtime: BrowserRuntime, workspaceId: string) {
    const { windows } = await windowManagerSnapshot(runtime, workspaceId);
    return Object.values(windows).filter(({ app }) => app === "browser");
  }

  // E2E-003
  test("shows a page beside its conversation while the operator types, and only there", async ({
    appPage,
    runtime,
  }) => {
    const workspaceId = await openProject(appPage, runtime);
    const review = await startAgent(appPage, runtime, workspaceId, reviewer);
    const shop = await startAgent(appPage, runtime, workspaceId, shopper);
    const reviewBrowser = sessionBrowser(appPage, workspaceId, review.sessionId);
    const shopBrowser = sessionBrowser(appPage, workspaceId, shop.sessionId);

    await shop.composer.click();
    await appPage.keyboard.type("The total ");
    // The review is not on screen, so its page opens nothing. The shop's page comes after it.
    const contrast = await review.open(site.url("/contrast"), { reveal: true });
    const cart = await shop.open(site.url("/cart"), { reveal: true });
    await expect(shopBrowser).toBeVisible();
    await expect(shop.window).toBeVisible();
    await expect(shop.composer).toBeFocused();
    await appPage.keyboard.type("is wrong");
    await expect(shop.composer).toHaveText("The total is wrong");
    await expect(browserStripTab(shopBrowser, cart).getByRole("tab")).toHaveAttribute(
      "aria-selected",
      "true"
    );
    await expect(reviewBrowser).toHaveCount(0);

    const receipt = await shop.open(site.url("/receipt"), { reveal: true });
    await expect(browserStripTab(shopBrowser, receipt).getByRole("tab")).toHaveAttribute(
      "aria-selected",
      "true"
    );
    await expect(shopBrowser.getByRole("tab")).toHaveCount(2);
    await expect(shop.composer).toBeFocused();
    const [window, ...others] = await browserWindows(runtime, workspaceId);
    expect(others).toEqual([]);
    expect(window?.instance_key).toBe(`${workspaceId}:session:${shop.sessionId}`);
    const beside = tabForWindow(await windowManagerSnapshot(runtime, workspaceId), shop.windowId);
    expect(beside && nodeWindowIds(beside.root)).toEqual([shop.windowId, window?.id]);

    // The operator returns to the review. Its old page stays quiet, and a new one opens there.
    await showTab(appPage, runtime, workspaceId, review.windowId);
    await expect(review.window).toBeVisible();
    await expect(reviewBrowser).toHaveCount(0);
    const focus = await review.open(site.url("/focus"), { reveal: true });
    await expect(reviewBrowser).toBeVisible();
    await expect(browserStripTab(reviewBrowser, focus).getByRole("tab")).toHaveAttribute(
      "aria-selected",
      "true"
    );
    await expect(browserStripTab(reviewBrowser, contrast)).toBeVisible();
    await expect(reviewBrowser.getByRole("tab")).toHaveCount(2);
    const keys = (await browserWindows(runtime, workspaceId)).map(entry => entry.instance_key);
    expect(keys.sort()).toEqual(
      [review, shop].map(agent => `${workspaceId}:session:${agent.sessionId}`).sort()
    );
  });

  // E2E-004
  test("collapses a subagent's group, closes one, and returns its last page with the keyboard", async ({
    appPage,
    runtime,
  }) => {
    await appPage.setViewportSize({ width: 1440, height: 900 });
    const workspaceId = await openProject(appPage, runtime);
    const parent = await createNamedSessionForAgent(
      runtime,
      workspaceId,
      "Review the checkout",
      shopper
    );
    const checkout = await startAgent(appPage, runtime, workspaceId, reviewer, {
      name: "Checkout reviewer",
      parentSessionId: parent.id,
    });
    await checkout.open(site.url("/cart"));
    await checkout.open(site.url("/receipt"));
    const accessibility = await startAgent(appPage, runtime, workspaceId, auditor, {
      name: "Accessibility reviewer",
      parentSessionId: parent.id,
    });
    const contrast = await accessibility.open(site.url("/contrast"));
    const focus = await accessibility.open(site.url("/focus"));
    const closeRequests: unknown[] = [];
    appPage.on("request", request => {
      if (new URL(request.url()).pathname.endsWith("/browser-close"))
        closeRequests.push(request.postDataJSON());
    });

    await appPage.goto(runtime.url(`/agents/${shopper}/sessions/${parent.id}`), {
      waitUntil: "domcontentloaded",
    });
    const conversation = sessionWindow(appPage, parent.id);
    await conversation.getByRole("button", { name: /^Browser, 4 tabs/ }).click({ timeout: 20_000 });
    const browser = sessionBrowser(appPage, workspaceId, parent.id);
    const strip = browser.locator('[data-slot="tab-strip"]');
    const groups = strip.getByRole("group");
    await expect(groups).toHaveCount(2, { timeout: 20_000 });
    // No page is on screen, so the close and the reopen decide the selected page.
    await browser.getByRole("button", { name: "New tab", exact: true }).click();
    await expect(strip.getByRole("tab", { selected: true })).toHaveCount(0);

    const reviewed = strip.getByRole("button", { name: /^Checkout reviewer, 2 tabs/ });
    await reviewed.click();
    await expect(reviewed).toHaveAttribute("aria-expanded", "false");
    await expect(strip.getByRole("tab")).toHaveCount(2);

    await strip
      .getByRole("button", { name: /^Accessibility reviewer, 2 tabs/ })
      .click({ button: "right" });
    await appPage.getByRole("menuitem", { name: "Close group" }).click();
    await expect(groups).toHaveCount(1);
    await expect(appPage.getByRole("dialog")).toHaveCount(0);
    expect(closeRequests).toEqual([
      {
        tabs: [
          { tab_id: contrast, life: 1 },
          { tab_id: focus, life: 1 },
        ],
      },
    ]);

    await appPage.keyboard.press("ControlOrMeta+Shift+T");
    await expect(
      strip.getByRole("button", { name: /^Accessibility reviewer, 1 tab(?:,|$)/ })
    ).toBeVisible();
    const returned = browserStripTab(browser, focus).getByRole("tab");
    await expect(returned).toHaveAttribute("aria-selected", "true");
    // Each read of the layout moves a window off a page that the daemon does not have open.
    await expect
      .poll(async () =>
        (await browserWindows(runtime, workspaceId)).map(({ route }) => route.pathname)
      )
      .toEqual([`/browser/${focus}`]);
    await expect(returned).toHaveAttribute("aria-selected", "true");
    await expect(browserStripTab(browser, contrast)).toHaveCount(0);
    await expect(reviewed).toHaveAttribute("aria-expanded", "false");
  });

  // E2E-005
  test("closes an agent's page with one click and returns the window and its pages", async ({
    appPage,
    runtime,
  }) => {
    const workspaceId = await openProject(appPage, runtime);
    const shop = await startAgent(appPage, runtime, workspaceId, shopper);
    const browser = sessionBrowser(appPage, workspaceId, shop.sessionId);
    const cart = await shop.open(site.url("/cart"), { reveal: true });
    await expect(browserStripTab(browser, cart)).toBeVisible();
    const receipt = await shop.open(site.url("/receipt"), { reveal: true });
    const receiptTab = browserStripTab(browser, receipt);
    await expect(receiptTab.getByRole("tab")).toHaveAttribute("aria-selected", "true");
    const { control } = toolOutput<{ control: { owner: string } }>(
      await shop.call("control", { tab_id: receipt, action: "take" })
    );
    expect(control.owner).not.toMatch(/^(?:human:|unclaimed)/);

    await receiptTab.hover();
    await receiptTab.getByRole("button", { name: "Close tab" }).click();
    await expect(receiptTab).toHaveCount(0);
    await expect(browserStripTab(browser, cart).getByRole("tab")).toHaveAttribute(
      "aria-selected",
      "true"
    );
    await expect(appPage.getByRole("dialog").or(appPage.getByRole("alertdialog"))).toHaveCount(0);
    await expect(appPage.locator("[data-sonner-toast]").filter({ hasText: /tab/i })).toHaveCount(0);
    const refused = await shop.call("snapshot", { tab_id: receipt });
    expect(refused.isError).toBe(true);
    expect(refused.structuredContent).toMatchObject({ reason: "closed_by_user", retryable: false });
    expect(JSON.stringify(refused.content)).toContain(
      "browser_tab_not_found: The operator closed this tab."
    );

    await appPage.keyboard.press("ControlOrMeta+w");
    await expect(browser).toHaveCount(0);
    await expect(shop.window).toBeVisible();

    await appPage.keyboard.press("ControlOrMeta+Shift+T");
    await expect(browserStripTab(browser, cart).getByRole("tab")).toHaveAttribute(
      "aria-selected",
      "true"
    );
    await expect(browser.getByRole("combobox", { name: "Address" })).toHaveValue(site.url("/cart"));
    await expect(receiptTab).toHaveCount(0);
    await appPage.keyboard.press("ControlOrMeta+Shift+T");
    await expect(receiptTab.getByRole("tab")).toHaveAttribute("aria-selected", "true");
    await expect(browser).toHaveCount(1);

    // A split puts the page in a second window, and the first window shows the next page.
    await appPage.setViewportSize({ width: 1440, height: 900 });
    const [first] = await browserWindows(runtime, workspaceId);
    if (!first) throw new Error("The Browser has no window");
    await receiptTab.getByRole("tab").click({ button: "right" });
    await appPage.getByRole("menuitem", { name: "Open in split", exact: true }).click();
    await expect(browser).toHaveCount(2);
    await expect
      .poll(async () =>
        (await browserWindows(runtime, workspaceId))
          .map(({ id, instance_key, route }) => ({
            first: id === first.id,
            instance_key,
            pathname: route.pathname,
          }))
          .sort((a, b) => Number(b.first) - Number(a.first))
      )
      .toEqual([
        { first: true, instance_key: first.instance_key, pathname: `/browser/${cart}` },
        { first: false, instance_key: first.instance_key, pathname: `/browser/${receipt}` },
      ]);
    for (const tabId of [cart, receipt]) {
      const selected = appPage.locator(
        `[data-tab-id="${tabId}"] [role="tab"][aria-selected="true"]`
      );
      await expect(browser.filter({ has: selected })).toBeVisible();
    }
  });

  // E2E-008
  test("takes a subagent's sign-in from the parent conversation to done", async ({
    appPage,
    runtime,
  }) => {
    const { browser, conversation, subagent, tabId, url } = await openReviewedSession(
      appPage,
      runtime,
      "/login"
    );
    const answer = subagent.call("request_login", {
      tab_id: tabId,
      reason: "It compares the staging checkout",
    });
    const request = conversation.getByRole("region", {
      name: `Checkout reviewer needs you to sign in to ${new URL(url).host}`,
    });
    await expect(request).toContainText("It compares the staging checkout.", { timeout: 20_000 });
    await expect(
      conversation.getByRole("button", {
        name: "Browser, 1 tab, Checkout reviewer needs you to sign in",
      })
    ).toHaveAttribute("aria-pressed", "false");

    await request.getByRole("button", { name: "Open tab" }).click();
    await expect(browser.getByRole("combobox", { name: "Address" })).toHaveValue(url, {
      timeout: 20_000,
    });
    await expect(conversation).toBeVisible();
    await browser.getByRole("button", { name: "Done signing in" }).click();
    expect(toolOutput<{ outcome: string }>(await answer).outcome).toBe("completed");

    // The subagent continues on the page. An idle agent leaves the button after three seconds.
    const work = subagent.call("wait", { tab_id: tabId, text: "Signed in", timeout_ms: 8_000 });
    await expect(browser.getByRole("button", { name: "Done signing in" })).toHaveCount(0);
    await expect(
      conversation.getByRole("button", { name: "Browser, 1 tab, Checkout reviewer is browsing" })
    ).toHaveAttribute("aria-pressed", "true");
    await expect(conversation.locator('[data-slot="session-sign-in-list"]')).toHaveCount(0);
    await work;
  });

  // E2E-012
  test("adds a page image and its address to the conversation", async ({ appPage, runtime }) => {
    const { browser, conversation, url } = await openReviewedSession(appPage, runtime, "/cart");
    const { composerTextarea, composerAttachmentTile } = sessionWindowSelectors(
      conversation,
      appPage
    );
    await composerTextarea.fill("Why is the total wrong?");
    await conversation.getByRole("button", { name: /^Browser, 1 tab/ }).click();
    await expect(browser.getByRole("combobox", { name: "Address" })).toHaveValue(url, {
      timeout: 20_000,
    });
    await browser.getByRole("button", { name: "More", exact: true }).click();
    await appPage.getByRole("menuitem", { name: "Add screenshot to conversation" }).click();

    await expect(composerAttachmentTile).toHaveAttribute("data-state", "ready", {
      timeout: 15_000,
    });
    await expect(
      conversation.getByRole("button", { name: "Remove cart.png", exact: true })
    ).toBeAttached();
    await expect(composerTextarea).toContainText("Why is the total wrong?");
    await expect(composerTextarea).toContainText(url);
    await expect(composerTextarea).toBeFocused();
  });

  // E2E-011
  test("keeps the pages of five saved v0.8.14 windows in one Browser for each session", async ({
    appPage,
    runtime,
  }) => {
    const workspaceId = await openProject(appPage, runtime);
    const shop = await startAgent(appPage, runtime, workspaceId, shopper);
    const cart = await shop.open(site.url("/cart"));
    const pinned = await shop.open(site.url("/orders"));
    const split = await shop.open(site.url("/stock"));
    const receipt = await shop.open(site.url("/receipt"));
    const { tab_id: notes } = await runtime.requestJSON<{ tab_id: string }>(
      `/api/workspaces/${encodeURIComponent(workspaceId)}/browsers`,
      { method: "POST", body: JSON.stringify({ url: site.url("/notes") }) }
    );
    await shop.close();
    agents = [];
    await runtime.requestJSON(
      `/api/workspaces/${encodeURIComponent(workspaceId)}/sessions/${encodeURIComponent(shop.sessionId)}/prompt/cancel`,
      { method: "POST" }
    );

    await appPage.goto("about:blank");
    const saved = await seedLegacyBrowserWindows(runtime, {
      workspaceId,
      plain: [cart, notes, receipt],
      pinned: [pinned],
      split,
    });
    const savedKeys = Object.values(saved.windows)
      .filter(({ app }) => app === "browser")
      .map(entry => entry.instance_key);
    expect(savedKeys.sort()).toEqual([cart, notes, pinned, receipt, split].sort());
    await restartRetiredKnowledgeWindowRuntime(runtime);
    await appPage.goto(runtime.url("/"), { waitUntil: "domcontentloaded" });
    await ensureProjectWorkspace(appPage, runtime);

    // The cart was on screen, so its window stays and the window of the receipt goes.
    const sessionKey = `${workspaceId}:session:${shop.sessionId}`;
    const upgraded = await windowManagerSnapshot(runtime, workspaceId);
    expect(
      Object.fromEntries(
        Object.values(upgraded.windows)
          .filter(({ app }) => app === "browser")
          .map(entry => [entry.id, [entry.instance_key, entry.route.pathname]])
      )
    ).toEqual({
      [legacyBrowserWindowId(cart)]: [sessionKey, `/browser/${cart}`],
      [legacyBrowserWindowId(notes)]: [workspaceId, `/browser/${notes}`],
      [legacyBrowserWindowId(pinned)]: [sessionKey, `/browser/${pinned}`],
      [legacyBrowserWindowId(split)]: [sessionKey, `/browser/${split}`],
    });
    expect(tabForWindow(upgraded, legacyBrowserWindowId(pinned))?.pinned).toBe(true);
    const conversation = tabForWindow(upgraded, shop.windowId);
    expect(conversation && nodeWindowIds(conversation.root)).toEqual([
      shop.windowId,
      legacyBrowserWindowId(split),
    ]);

    await showTab(appPage, runtime, workspaceId, legacyBrowserWindowId(cart));
    const browser = appPage.getByTestId(`os-window-${legacyBrowserWindowId(cart)}`);
    await expect(browserStripTab(browser, cart).getByRole("tab")).toHaveAttribute(
      "aria-selected",
      "true"
    );
    const group = browser.locator('[data-slot="tab-strip"]').getByRole("group");
    await expect(group).toHaveCount(1);
    await expect(group.getByRole("tab")).toHaveCount(4);
    for (const page of [cart, pinned, split, receipt]) {
      await expect(browserStripTab(browser, page)).toHaveCount(1);
    }
    await expect(browserStripTab(browser, notes)).toHaveCount(0);
  });

  // The operator uses pages in the picture that the daemon streams.
  test.describe("pages that the operator uses", () => {
    const blue = "#1d4ed8";
    const green = "#15803d";
    const purple = "#7e22ce";

    /** A page that the operator opened. With a session, it is in the Browser of that session. */
    async function openOperatorPage(
      runtime: BrowserRuntime,
      workspaceId: string,
      pathname: string,
      sessionId?: string
    ): Promise<string> {
      const { tab_id } = await runtime.requestJSON<{ tab_id: string }>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/browsers`,
        {
          method: "POST",
          body: JSON.stringify({ url: site.url(pathname), session_id: sessionId }),
        }
      );
      return tab_id;
    }

    async function showWorkspacePage(
      page: Page,
      runtime: BrowserRuntime,
      tabId: string
    ): Promise<Locator> {
      await page.goto(runtime.url(`/browser/${tabId}`), { waitUntil: "domcontentloaded" });
      await completeOnboardingIfPrompted(page);
      return appWindow(page, "browser");
    }

    const stripTabs = (browser: Locator) => browser.locator('[data-slot="tab-strip-tab"]');
    const activeTab = (browser: Locator) => browser.getByRole("tab", { selected: true });
    const allowClipboard = (page: Page, runtime: BrowserRuntime) =>
      page.context().grantPermissions(["clipboard-read", "clipboard-write"], {
        origin: new URL(runtime.url("/")).origin,
      });
    const clipboardText = (page: Page) =>
      page.evaluate(async () => (await navigator.clipboard.readText()).trim());

    // E2E-007
    test("returns control to the waiting agent after the operator stops", async ({
      appPage,
      runtime,
    }) => {
      const timeoutSeconds = 10;
      const { config } = await runtime.requestJSON<{
        config: Record<string, unknown> & { browser: Record<string, unknown> };
      }>("/api/settings/general");
      await runtime.requestJSON("/api/settings/general", {
        method: "PATCH",
        body: JSON.stringify({
          config: {
            ...config,
            browser: { ...config.browser, human_control_timeout: `${timeoutSeconds}s` },
          },
        }),
      });
      const step = `<button onclick="this.step = (this.step ?? 0) + 1; document.title = 'Step ' + this.step">Next</button>`;
      site.serve("/checkout", browserRowPage(purple, step));
      const { browser, conversation, subagent, tabId } = await openReviewedSession(
        appPage,
        runtime,
        "/checkout"
      );
      await conversation.getByRole("button", { name: /^Browser, 1 tab/ }).click();
      await browserPageOnScreen(browser, purple);
      const strip = browser.getByRole("status");
      const agentHasControl = strip.filter({ hasText: "Checkout reviewer uses this page." });
      const operatorHasControl = strip.filter({ hasText: "You have control." });

      toolOutput(await subagent.call("control", { tab_id: tabId, action: "take" }));
      await expect(agentHasControl).toContainText("You can scroll, find, zoom and copy.");
      await browser.getByRole("button", { name: "Take control", exact: true }).click();
      await expect(operatorHasControl).toBeVisible();
      await expect(browser.getByRole("button", { name: "Return to agent" })).toBeEnabled();

      const click = { tab_id: tabId, action: "click", selector: "button" };
      const refused = await subagent.call("act", click);
      expect(refused.isError).toBe(true);
      expect(refused.structuredContent).toMatchObject({ release_after_seconds: timeoutSeconds });
      expect(JSON.stringify(refused.content)).toMatch(
        /browser_control_human: .*Call browser_wait with control_available/
      );
      const waiting = subagent.call("wait", {
        tab_id: tabId,
        control_available: true,
        timeout_ms: 45_000,
      });
      await expect(operatorHasControl).toContainText("Checkout reviewer is waiting.");

      const lastInput = Date.now();
      await clickBrowserRow(await browserPageOnScreen(browser, purple), 0);
      await expect(browserStripTab(browser, tabId)).toContainText("Step 1");
      // The agent can read the page of the operator.
      expect(
        toolOutput<{ title: string }>(await subagent.call("get", { tab_id: tabId })).title
      ).toBe("Step 1");

      // The operator does nothing more. The time starts at the last input, not at the take.
      expect(toolOutput(await waiting)).toMatchObject({
        matched: true,
        condition: "control_available",
      });
      expect(Date.now() - lastInput).toBeGreaterThanOrEqual(timeoutSeconds * 1_000);
      await expect(operatorHasControl).toHaveCount(0);
      toolOutput(await subagent.call("act", click));
      await expect(agentHasControl).toBeVisible();
      await expect(browserStripTab(browser, tabId)).toContainText("Step 2");
    });

    test("returns control and unsaved text after a blocked agent press", async ({
      appPage,
      runtime,
    }) => {
      const held = createDeferred<string>();
      site.serve("/hold", held.promise);
      site.serve(
        "/draft",
        browserRowPage(
          purple,
          `<button id="press" onmousedown="
            const request = new XMLHttpRequest();
            request.open('GET', '/hold', false);
            request.send();
          ">Press</button>`,
          `<button onclick="document.title = document.querySelector('input').value">Read draft</button>`,
          "<input>"
        )
      );
      const { browser, conversation, subagent, tabId, workspaceId } = await openReviewedSession(
        appPage,
        runtime,
        "/draft"
      );
      await conversation.getByRole("button", { name: /^Browser, 1 tab/ }).click();
      await browserPageOnScreen(browser, purple);
      const tab = { tab_id: tabId };
      const control = async () => {
        const result = await runtime.requestJSON<{
          control: { owner: string; epoch: number; draining: boolean };
        }>(`/api/workspaces/${workspaceId}/browsers/${tabId}`);
        return result.control;
      };
      toolOutput(await subagent.call("control", { ...tab, action: "take" }));
      toolOutput(
        await subagent.call("act", { ...tab, action: "fill", selector: "input", text: "Draft 42" })
      );
      const before = await control();
      expect(before.owner).toMatch(/^agent:/);
      const take = browser.getByRole("button", { name: "Take control", exact: true });
      await expect(take).toBeEnabled();
      const press = subagent.call("act", { ...tab, action: "click", selector: "#press" });
      try {
        await expect.poll(() => site.requests()).toContain("/hold");
        await take.click();
        await expect.poll(control).toMatchObject({ epoch: before.epoch + 1, draining: true });
      } finally {
        // A synchronous request blocks the renderer during the press, beyond the input deadline.
        held.resolve(delayResponse(1_500, "released"));
      }
      expect((await press).isError).toBe(true);
      await expect.poll(control).toMatchObject({
        owner: expect.stringMatching(/^human:/),
        epoch: before.epoch + 1,
        draining: false,
      });
      await expect(
        browser.getByRole("status").filter({ hasText: "You have control." })
      ).toBeVisible();
      await clickBrowserRow(await browserPageOnScreen(browser, purple), 1);
      await expect(browserStripTab(browser, tabId)).toContainText("Draft 42");
      expect(site.requests().filter(path => path === "/draft")).toHaveLength(1);
    });

    // E2E-009
    test("opens links in tabs, blocks a page without a click, and completes a sign-in pop-up", async ({
      appPage,
      runtime,
    }) => {
      const adReady = createDeferred<string>();
      site.serve(
        "/home",
        browserRowPage(
          blue,
          `<a href="/terms">Terms</a>`,
          `<a href="/report" target="_blank">Report</a>`,
          `<button onclick="window.open('/signin', 'signin', 'width=480,height=640')">Sign in</button>`,
          `<script>onmessage = ({ data }) => { document.title = data; }</script>`
        )
      );
      site.serve("/orders", browserRowPage(green, `<script>window.open("/coupon")</script>`));
      site.serve("/ad-ready", adReady.promise);
      site.serve(
        "/news",
        browserRowPage(
          green,
          `<script>fetch("/ad-ready").then(() => window.open("/advert"))</script>`
        )
      );
      site.serve(
        "/signin",
        browserRowPage(
          purple,
          `<a href="/privacy" target="_blank">Privacy</a>`,
          `<button onclick="window.opener.postMessage('signed in', location.origin); window.close()">Continue</button>`
        )
      );
      const workspaceId = await openProject(appPage, runtime);
      const home = await openOperatorPage(runtime, workspaceId, "/home");
      await openOperatorPage(runtime, workspaceId, "/orders");
      const browser = await showWorkspacePage(appPage, runtime, home);
      const homeTab = browserStripTab(browser, home).getByRole("tab");
      const address = browser.getByRole("combobox", { name: "Address" });
      await expect(stripTabs(browser)).toContainText(["home", "orders"]);

      await clickBrowserRow(await browserPageOnScreen(browser, blue), 0, {
        modifiers: ["ControlOrMeta"],
      });
      await expect(stripTabs(browser)).toContainText(["home", "terms", "orders"]);
      await expect(homeTab).toHaveAttribute("aria-selected", "true");
      await clickBrowserRow(await browserPageOnScreen(browser, blue), 1);
      await expect(stripTabs(browser)).toContainText(["home", "terms", "report", "orders"]);
      await expect(activeTab(browser)).toHaveAccessibleName(/^report/);
      await expect(address).toHaveValue(site.url("/report"));

      // Nobody clicks in this page, so its window stays blocked until the operator opens it.
      await address.fill(site.url("/news"));
      await address.press("Enter");
      await browserPageOnScreen(browser, green);
      adReady.resolve("");
      const blocked = browser.getByRole("button", { name: "1 pop-up blocked" });
      await expect(blocked).toBeVisible();
      await expect(stripTabs(browser)).toContainText(["home", "terms", "news", "orders"]);
      await expect(appPage.getByRole("button", { name: /^(?:Allow|Block)$/ })).toHaveCount(0);
      await blocked.click();
      await appPage.getByRole("menuitem", { name: /\/advert/ }).click();
      await expect(activeTab(browser)).toHaveAccessibleName(/^advert/);
      await expect(address).toHaveValue(site.url("/advert"));

      await homeTab.click();
      await clickBrowserRow(await browserPageOnScreen(browser, blue), 2);
      await expect(activeTab(browser)).toHaveAccessibleName(/^signin/);
      await clickBrowserRow(await browserPageOnScreen(browser, purple), 0);
      await expect(activeTab(browser)).toHaveAccessibleName(/^privacy/);
      await browser.getByRole("tab", { name: /^signin/ }).click();
      await clickBrowserRow(await browserPageOnScreen(browser, purple), 1);
      // The pop-up reports to its opener and closes itself. The page that it opened stays.
      await expect(homeTab).toHaveAccessibleName(/^signed in/);
      await expect(browser.getByRole("tab", { name: /^signin/ })).toHaveCount(0);
      await expect(browser.getByRole("tab", { name: /^privacy/ })).toHaveCount(1);

      // This page tried to open its window during its load, before the operator showed it.
      await browser.getByRole("tab", { name: /^orders/ }).click();
      await browserPageOnScreen(browser, green);
      await expect(browser.getByRole("tab", { name: /^coupon/ })).toHaveCount(0);
      await blocked.click();
      await appPage.getByRole("menuitem", { name: /\/coupon/ }).click();
      await expect(activeTab(browser)).toHaveAccessibleName(/^coupon/);
    });

    // E2E-014
    test("saves the operator's download, keeps the agent's, and copies a selection", async ({
      appPage,
      runtime,
    }) => {
      const invoice = "item,total\nshirt,42\n";
      site.serve("/invoice.csv", { file: invoice });
      const invoiceLink = `<a href="/invoice.csv">Invoice</a>`;
      site.serve("/exports", browserRowPage(green, invoiceLink));
      site.serve("/files", browserRowPage(blue, invoiceLink, `<p>Total 42 EUR</p>`));
      const { browser, conversation, subagent, tabId, workspaceId } = await openReviewedSession(
        appPage,
        runtime,
        "/exports"
      );
      const own = await openOperatorPage(runtime, workspaceId, "/files", subagent.sessionId);
      await allowClipboard(appPage, runtime);
      let savedFiles = 0;
      appPage.on("download", () => (savedFiles += 1));
      const downloads = browser.getByRole("button", { name: "Downloads (1)" });
      const list = appPage.getByRole("dialog", { name: "Downloads" });
      const save = list.getByRole("button", { name: "Save invoice.csv" });
      async function expectSaved(action: () => Promise<void>) {
        const [download] = await Promise.all([appPage.waitForEvent("download"), action()]);
        expect(download.suggestedFilename()).toBe("invoice.csv");
        expect(await readFile(await download.path(), "utf8")).toBe(invoice);
      }

      await conversation.getByRole("button", { name: /^Browser, 2 tabs/ }).click();
      await browserStripTab(browser, own).getByRole("tab").click();
      const page = await browserPageOnScreen(browser, blue);
      await expectSaved(() => clickBrowserRow(page, 0));
      expect(site.requests().filter(path => path === "/invoice.csv")).toHaveLength(1);
      await downloads.click();
      await expect(list).toContainText("invoice.csv");
      await expect(save).toHaveCount(0);
      await expect(list).not.toContainText("Not saved yet");
      await appPage.keyboard.press("Escape");
      await expect(list).toHaveCount(0);

      await clickBrowserRow(page, 1, { clickCount: 3 });
      await appPage.keyboard.press("ControlOrMeta+c");
      await expect.poll(() => clipboardText(appPage)).toBe("Total 42 EUR");

      await browserStripTab(browser, tabId).getByRole("tab").click();
      await expect(downloads).toHaveCount(0);
      toolOutput(await subagent.call("act", { tab_id: tabId, action: "click", selector: "a" }));
      await downloads.click();
      await expect(list).toContainText("Not saved yet");
      expect(savedFiles).toBe(1);
      await expectSaved(() => save.click());
      await expect(save).toHaveCount(0);
      expect(savedFiles).toBe(2);
      expect(site.requests().filter(path => path === "/invoice.csv")).toHaveLength(2);
    });

    // E2E-015
    test("opens a link and copies its address from the menu of the page", async ({
      appPage,
      runtime,
    }) => {
      site.serve("/home", browserRowPage(blue, `<a href="/report">Report</a>`));
      const workspaceId = await openProject(appPage, runtime);
      const home = await openOperatorPage(runtime, workspaceId, "/home");
      const browser = await showWorkspacePage(appPage, runtime, home);
      await allowClipboard(appPage, runtime);
      const menuItems = appPage.getByRole("menuitem");

      await clickBrowserRow(await browserPageOnScreen(browser, blue), 0, { button: "right" });
      // A streamed page has no Inspect.
      await expect(menuItems).toHaveText(["Open in new tab", "Copy link address"]);
      await menuItems.filter({ hasText: "Open in new tab" }).click();
      await expect(stripTabs(browser)).toContainText(["home", "report"]);
      await expect(activeTab(browser)).toHaveAccessibleName(/^home/);

      await clickBrowserRow(await browserPageOnScreen(browser, blue), 0, { button: "right" });
      await menuItems.filter({ hasText: "Copy link address" }).click();
      await expect.poll(() => clipboardText(appPage)).toBe(site.url("/report"));

      await browser.getByRole("tab", { name: /^report/ }).click();
      await expect(browser.getByRole("combobox", { name: "Address" })).toHaveValue(
        site.url("/report")
      );
    });

    // E2E-010, the streamed page
    test("keeps CompozyOS shortcuts in a page and gives the page its own first", async ({
      appPage,
      runtime,
    }) => {
      const workspaceId = await openProject(appPage, runtime);
      const ownSearch = `<script>
        addEventListener("keydown", event => {
          if (event.code !== "KeyK" || !(event.metaKey || event.ctrlKey)) return;
          event.preventDefault();
          top.document.title = "Own search";
        });
      </script>`;
      site.serve("/orders", browserRowPage(blue));
      site.serve("/search", browserRowPage(green, ownSearch));
      site.serve(
        "/embedded",
        `<iframe src="/search" style="position:fixed;inset:0;width:100%;height:100%;border:0"></iframe>`
      );
      const orders = await openOperatorPage(runtime, workspaceId, "/orders");
      const embedded = await openOperatorPage(runtime, workspaceId, "/embedded");
      const search = await openOperatorPage(runtime, workspaceId, "/search");
      const browser = await showWorkspacePage(appPage, runtime, orders);
      const tab = (id: string) => browserStripTab(browser, id).getByRole("tab");
      const palette = appPage.getByTestId("os-command-palette");
      const focusPage = async (color: string) => {
        await (await browserPageOnScreen(browser, color)).click();
        await expect(browser.getByLabel("Browser keyboard input")).toBeFocused();
      };

      await focusPage(blue);
      await appPage.keyboard.press("ControlOrMeta+k");
      await expect(palette).toBeVisible();
      await appPage.keyboard.press("Escape");
      await expect(palette).toHaveCount(0);

      await focusPage(blue);
      await appPage.keyboard.press("ControlOrMeta+t");
      await expect(browser.getByRole("combobox", { name: "Address" })).toBeFocused();
      await expect(activeTab(browser)).toHaveCount(0);
      await expect(stripTabs(browser)).toHaveCount(3);
      const { windows } = await windowManagerSnapshot(runtime, workspaceId);
      expect(Object.values(windows).filter(({ app }) => app === "new-tab")).toEqual([]);

      // The second page has the focus in the document itself, and the first one in an iframe.
      for (const id of [embedded, search]) {
        await tab(id).click();
        await expect(tab(id)).toHaveAttribute("aria-selected", "true");
        await focusPage(green);
        await appPage.keyboard.press("ControlOrMeta+k");
        await expect(browserStripTab(browser, id)).toContainText("Own search");
        await expect(palette).toHaveCount(0);
      }

      await appPage.keyboard.press("ControlOrMeta+w");
      await expect(browserStripTab(browser, search)).toHaveCount(0);
      await expect(activeTab(browser)).toHaveCount(1);
      await appPage.keyboard.press("ControlOrMeta+Shift+T");
      await expect(tab(search)).toHaveAttribute("aria-selected", "true");
    });

    // Browser quality: the toolbar around a page that the operator uses.
    test.describe("control, load and address", () => {
      test("uses one desktop tab for a User page and closes it with its window", async ({
        appPage,
      }, testInfo) => {
        site.serve("/personal", browserRowPage(green, "Personal page"));
        await completeOnboardingIfPrompted(appPage);
        await expect(appPage.locator('[data-slot="os-menubar-workspace"]')).toContainText(
          "All projects"
        );
        const browser = await openAppWindow(appPage, "Browser", "browser");
        const original = await windowID(browser);
        const address = browser.getByRole("combobox", { name: "Address" });
        await address.fill(site.url("/personal"));
        await address.press("Enter");
        await browserPageOnScreen(browser, green);
        expect(await windowID(browser)).toBe(original);
        await expect(stripTabs(browser)).toHaveCount(1);
        const id = await stripTabs(browser).getAttribute("data-tab-id");
        if (!id) throw new Error("The Browser tab has no ID.");
        const root = appPage.locator("html");
        for (const width of [320, 2560]) {
          await appPage.setViewportSize({ width, height: width === 320 ? 800 : 1440 });
          for (const theme of ["dark", "light"]) {
            if ((await root.getAttribute("data-theme")) !== theme)
              await appPage.locator("button[data-resolved-theme]:visible").click();
            await expect(root).toHaveAttribute("data-theme", theme);
            await expect(browserStripTab(browser, id)).toBeVisible();
            await browserPageOnScreen(browser, green);
            expect(await windowID(browser)).toBe(original);
            await appPage.screenshot({
              animations: "disabled",
              path: testInfo.outputPath(`browser-ui-user-page-${theme}-${width}.png`),
            });
          }
        }
        const closePageWindow = async () => {
          const closed = appPage.waitForResponse(
            response =>
              response.request().method() === "DELETE" &&
              new URL(response.url()).pathname.endsWith(`/browsers/${id}`)
          );
          await closeAppWindow(appPage, browser);
          const response = await closed;
          expect(response.ok()).toBe(true);
          expect(await response.json()).toMatchObject({ closed: true, tab_id: id });
        };
        await closePageWindow();
        await appPage.keyboard.press("ControlOrMeta+Shift+T");
        await expect(browserStripTab(browser, id)).toBeVisible();
        await browserPageOnScreen(browser, green);
        expect(await windowID(browser)).toBe(original);
        await expect(stripTabs(browser)).toHaveCount(1);
        await closePageWindow();
        const reopened = await openAppWindow(appPage, "Browser", "browser");
        await expect(reopened.getByRole("combobox", { name: "Address" })).toBeEditable();
        await expect(stripTabs(reopened)).toHaveCount(0);
      });

      test("opens a tab from Start before the first byte or the last image arrives", async ({
        appPage,
        runtime,
      }) => {
        const image = createDeferred<string>();
        const silent = createDeferred<string>();
        site.serve("/image", image.promise);
        site.serve("/silent", silent.promise);
        site.serve(
          "/partial",
          browserRowPage(
            green,
            `<button onclick="document.title = 'Clicked'">Click</button>`,
            `<img src="/image" alt="">
             <script>setTimeout(() => { document.title = "Still here"; }, 35000);</script>`
          )
        );
        await openProject(appPage, runtime);
        await appPage.goto(runtime.url("/browser"), { waitUntil: "domcontentloaded" });
        await completeOnboardingIfPrompted(appPage);
        const browser = appWindow(appPage, "browser");
        const address = browser.getByRole("combobox", { name: "Address" });
        const stalled = browser
          .getByRole("status")
          .filter({ hasText: `Still loading ${new URL(site.url("/")).host}` });
        const stop = browser.getByRole("button", { name: "Stop", exact: true }).last();
        try {
          await address.fill(site.url("/partial"));
          await address.press("Enter");
          const page = await browserPageOnScreen(browser, green);
          await clickBrowserRow(page, 0);
          await expect(activeTab(browser)).toContainText("Clicked");
          await expect(stalled).toBeVisible({ timeout: 20_000 });
          // The page must stay usable past the former 30-second open deadline.
          await expect(activeTab(browser)).toContainText("Still here", { timeout: 35_000 });
          await expect(stalled).toBeVisible();
          await clickBrowserRow(page, 0);
          await expect(activeTab(browser)).toContainText("Clicked");
          await stop.click();
          await expect(stalled).toHaveCount(0);

          await browser.getByRole("button", { name: "New tab", exact: true }).click();
          await expect(activeTab(browser)).toHaveCount(0);
          await address.fill(site.url("/silent"));
          await address.press("Enter");
          await expect(stripTabs(browser)).toHaveCount(2);
          await expect(address).toHaveValue(site.url("/silent"));
          await expect(stalled).toBeVisible({ timeout: 20_000 });
          await stop.click();
          await expect(stalled).toHaveCount(0);
          await expect(stripTabs(browser)).toHaveCount(2);
        } finally {
          image.resolve("");
          silent.resolve("");
        }
      });

      test("reloads a streamed receipt without submitting the order again", async ({
        appPage,
        runtime,
      }) => {
        const requests: { method: string | undefined; bytes: number }[] = [];
        site.serve(
          "/order",
          browserRowPage(
            blue,
            `<form method="post" action="/receipt">
              <input type="hidden" name="item" value="milk"><button>Order</button>
            </form>`
          )
        );
        site.serve("/receipt", (_, request) => {
          requests.push({
            method: request.method,
            bytes: Number(request.headers["content-length"] ?? 0),
          });
          return browserRowPage(
            request.method === "POST" ? green : purple,
            "<p>Order received</p>"
          );
        });
        const workspaceId = await openProject(appPage, runtime);
        const tabId = await openOperatorPage(runtime, workspaceId, "/order");
        const browser = await showWorkspacePage(appPage, runtime, tabId);
        const address = browser.getByRole("combobox", { name: "Address" });
        const form = await browserPageOnScreen(browser, blue);
        await expect(address).toHaveValue(site.url("/order"));

        await clickBrowserRow(form, 0);
        await browserPageOnScreen(browser, green);
        await expect(address).toHaveValue(site.url("/receipt"));
        const order = { method: "POST", bytes: "item=milk".length };
        expect(requests).toEqual([order]);

        await browser.getByRole("button", { name: "Reload", exact: true }).click();
        await browserPageOnScreen(browser, purple);
        await expect(address).toHaveValue(site.url("/receipt"));
        expect(requests).toEqual([order, { method: "GET", bytes: 0 }]);
      });

      // E2E-004
      test("keeps a page with an endless request usable, and Stop ends the load", async ({
        appPage,
        runtime,
      }, testInfo) => {
        const endless = createDeferred<string>();
        site.serve("/home", browserRowPage(blue));
        site.serve(
          "/slow",
          browserRowPage(
            green,
            `<button onclick="document.title = 'Clicked'">Click</button>`,
            `<img src="/endless" alt="">`
          )
        );
        site.serve("/endless", endless.promise);
        const workspaceId = await openProject(appPage, runtime);
        const tabId = await openOperatorPage(runtime, workspaceId, "/home");
        const browser = await showWorkspacePage(appPage, runtime, tabId);
        await browserPageOnScreen(browser, blue);
        const address = browser.getByRole("combobox", { name: "Address" });
        const back = browser.getByRole("button", { name: "Back", exact: true });
        await expect(address).toHaveValue(site.url("/home"));
        await expect(back).toBeDisabled();
        await address.fill(site.url("/slow"));
        await address.press("Enter");

        await clickBrowserRow(await browserPageOnScreen(browser, green), 0);
        await expect(browserStripTab(browser, tabId)).toContainText("Clicked");
        const stalled = browser
          .getByRole("status")
          .filter({ hasText: `Still loading ${new URL(site.url("/")).host}` });
        await expect(stalled).toBeVisible({ timeout: 20_000 });
        await expect(browser.getByText("This page could not load")).toHaveCount(0);
        await browser.screenshot({ path: testInfo.outputPath("browser-ui-slow-load.png") });
        await browser.getByRole("button", { name: "Stop", exact: true }).last().click();
        await expect(stalled).toHaveCount(0);
        await expect(browser.getByRole("button", { name: "Reload", exact: true })).toBeEnabled();
        await browserPageOnScreen(browser, green);
        endless.resolve("");
        await expect(back).toBeEnabled();
        await back.click();
        await browserPageOnScreen(browser, blue);
        await expect(address).toHaveValue(site.url("/home"));
        await expect(back).toBeDisabled();
      });

      // E2E-005
      test("keeps the bounds of the page when control changes", async ({
        appPage,
        runtime,
      }, testInfo) => {
        site.serve("/checkout", browserRowPage(blue));
        const { browser, conversation, subagent, tabId } = await openReviewedSession(
          appPage,
          runtime,
          "/checkout"
        );
        await conversation.getByRole("button", { name: /^Browser, 1 tab/ }).click();
        // The page area takes its bounds from the pane and starts on a whole device pixel. A new
        // picture can differ by one pixel, but it does not change these bounds.
        const area = (await browserPageOnScreen(browser, blue)).locator("..");
        const free = await area.boundingBox();
        expect(free).not.toBeNull();
        const take = browser.getByRole("button", { name: "Take control", exact: true });
        const giveBack = browser.getByRole("button", { name: "Return to agent", exact: true });

        toolOutput(await subagent.call("control", { tab_id: tabId, action: "take" }));
        await expect(take).toBeVisible();
        expect(await area.boundingBox()).toEqual(free);
        await browser.screenshot({ path: testInfo.outputPath("browser-ui-agent-has-control.png") });
        await take.click();
        await expect(giveBack).toBeVisible();
        expect(await area.boundingBox()).toEqual(free);
        await giveBack.click();
        await expect(giveBack).toHaveCount(0);
        expect(await area.boundingBox()).toEqual(free);
        toolOutput(await subagent.call("control", { tab_id: tabId, action: "take" }));
        await expect(take).toBeVisible();
        toolOutput(await subagent.call("control", { tab_id: tabId, action: "release" }));
        await expect(take).toHaveCount(0);
        expect(await area.boundingBox()).toEqual(free);
        await browserPageOnScreen(browser, blue);
      });

      // E2E-006
      test("searches for the typed text and leaves a matching tab where it is", async ({
        appPage,
        runtime,
      }, testInfo) => {
        const { config } = await runtime.requestJSON<{
          config: Record<string, unknown> & { browser: Record<string, unknown> };
        }>("/api/settings/general");
        await runtime.requestJSON("/api/settings/general", {
          method: "PATCH",
          body: JSON.stringify({
            config: {
              ...config,
              browser: {
                ...config.browser,
                search_engine: "custom",
                custom_search_url: site.url("/find?q=%s"),
              },
            },
          }),
        });
        site.serve("/home", browserRowPage(blue));
        site.serve("/find?q=react", browserRowPage(green));
        site.serve("/docs", `<script>document.title = "React docs"</script>`);
        const workspaceId = await openProject(appPage, runtime);
        const tabId = await openOperatorPage(runtime, workspaceId, "/home");
        const docs = await openOperatorPage(runtime, workspaceId, "/docs");
        const browser = await showWorkspacePage(appPage, runtime, tabId);
        await browserPageOnScreen(browser, blue);
        await expect(browserStripTab(browser, docs)).toContainText("React docs");

        const address = browser.getByRole("combobox", { name: "Address" });
        await address.click();
        await address.press("ControlOrMeta+a");
        await address.pressSequentially("react");
        const options = appPage.getByRole("option");
        await expect(options.first()).toHaveAccessibleName(/^react Search/);
        await expect(options.nth(1)).toHaveAccessibleName(/^React docs .*Switch to tab$/);
        await browser.screenshot({
          path: testInfo.outputPath("browser-ui-address-suggestions.png"),
        });
        await address.press("Enter");
        await browserPageOnScreen(browser, green);
        await expect(address).toHaveValue(site.url("/find?q=react"));
        await expect(browserStripTab(browser, tabId).getByRole("tab")).toHaveAttribute(
          "aria-selected",
          "true"
        );
        await expect(browserStripTab(browser, docs)).toContainText("React docs");
      });

      // E2E-013
      test("opens a self-signed local site after Trust and open, and does not ask again", async ({
        appPage,
        runtime,
      }, testInfo) => {
        const keyFile = testInfo.outputPath("site.key");
        const certFile = testInfo.outputPath("site.crt");
        await run("openssl", [
          "req",
          "-x509",
          "-newkey",
          "rsa:2048",
          "-nodes",
          "-days",
          "2",
          "-subj",
          "/CN=127.0.0.1",
          "-addext",
          "subjectAltName=IP:127.0.0.1",
          "-keyout",
          keyFile,
          "-out",
          certFile,
        ]);
        const cert = await readFile(certFile, "utf8");
        const secure = await startBrowserTestSite({ key: await readFile(keyFile, "utf8"), cert });
        try {
          site.serve("/home", browserRowPage(blue));
          secure.serve("/secure", browserRowPage(green));
          const workspaceId = await openProject(appPage, runtime);
          const tabId = await openOperatorPage(runtime, workspaceId, "/home");
          const browser = await showWorkspacePage(appPage, runtime, tabId);
          await browserPageOnScreen(browser, blue);
          const address = browser.getByRole("combobox", { name: "Address" });
          const visit = async (url: string) => {
            await address.fill(url);
            await address.press("Enter");
          };

          await visit(secure.url("/secure"));
          const refused = browser.getByRole("heading", { name: "This certificate is not trusted" });
          await expect(refused).toBeVisible();
          await expect(
            browser.getByText(new X509Certificate(cert).fingerprint256, { exact: true })
          ).toBeVisible();
          expect(secure.requests()).toEqual([]);
          await browser.screenshot({ path: testInfo.outputPath("browser-ui-certificate.png") });
          await browser.getByRole("button", { name: "Trust and open", exact: true }).click();
          await browserPageOnScreen(browser, green);

          await visit(site.url("/home"));
          await browserPageOnScreen(browser, blue);
          await visit(secure.url("/secure"));
          await browserPageOnScreen(browser, green);
          await expect(refused).toHaveCount(0);
        } finally {
          await secure.close();
        }
      });
    });
  });

  // The reader, the record key, the store and Chromium are real. Chrome and the Keychain are synthetic.
  test.describe("login import from Chrome", () => {
    const signedIn = "#15803d";
    const signedOut = "#b91c1c";
    const account = (host: string) => site.url("/account").replace("127.0.0.1", host);

    test.use({
      runtimeOptions: {
        ...browserAgentRuntimeOptions(shopper),
        chromeLogins: [
          { host: "127.0.0.1", name: "session", value: "shop" },
          { host: "localhost", name: "session", value: "mail" },
        ],
      },
    });
    test.beforeEach(() => {
      site.serve("/account", cookies =>
        /(?:^|; )session=(?:shop|mail)(?:;|$)/.test(cookies)
          ? browserRowPage(signedIn, "<p>Your orders</p>")
          : browserRowPage(signedOut, "<p>Sign in</p>")
      );
    });

    async function openStart(page: Page, runtime: BrowserRuntime) {
      await page.goto(runtime.url("/browser"), { waitUntil: "domcontentloaded" });
      await completeOnboardingIfPrompted(page);
      const browser = appWindow(page, "browser");
      return {
        browser,
        card: browser.getByRole("region", { name: "Stay signed in to your sites" }),
      };
    }

    async function visit(browser: Locator, url: string) {
      const address = browser.getByRole("combobox", { name: "Address" });
      await address.fill(url);
      await address.press("Enter");
    }

    // Login import E2E-001
    test("signs the operator in with the Chrome logins after one click", async ({
      appPage,
      runtime,
    }) => {
      await openProject(appPage, runtime);
      const { browser, card } = await openStart(appPage, runtime);
      await expect(card).toContainText("macOS will ask once for access to Chrome.");
      await card.getByRole("button", { name: "Import from Chrome" }).click();
      await expect(card.getByRole("status")).toHaveText("2 sites imported");

      await visit(browser, account("127.0.0.1"));
      await browserPageOnScreen(browser, signedIn);
    });

    // Login import E2E-002
    test("imports after a denied macOS prompt when the operator tries again", async ({
      appPage,
      runtime,
    }) => {
      if (!runtime.paths) throw new Error("The login import E2E requires a launch-mode runtime.");
      await openProject(appPage, runtime);
      await denyNextKeychainPrompt(runtime.paths.homeDir);
      const { card } = await openStart(appPage, runtime);
      await card.getByRole("button", { name: "Import from Chrome" }).click();
      await expect(card).toContainText(
        "macOS did not allow access to Chrome. Nothing was imported."
      );

      await card.getByRole("button", { name: "Try again" }).click();
      await expect(card.getByRole("status")).toHaveText("2 sites imported");
    });

    // Login import E2E-003
    test("imports only the selected sites and signs out after a removal", async ({
      appPage,
      runtime,
    }) => {
      await openProject(appPage, runtime);
      const start = await openStart(appPage, runtime);
      await start.card.getByRole("button", { name: "Choose sites" }).click();
      const sites = appPage.getByRole("dialog", { name: "Choose sites" });
      await sites.getByRole("checkbox", { name: "localhost" }).click();
      await sites.getByRole("button", { name: "Import 1 site" }).click();
      await expect(start.card.getByRole("status")).toHaveText("1 site imported");
      await visit(start.browser, account("127.0.0.1"));
      await browserPageOnScreen(start.browser, signedIn);
      await visit(start.browser, account("localhost"));
      await browserPageOnScreen(start.browser, signedOut);

      await appPage.goto(runtime.url("/settings/browser"), { waitUntil: "domcontentloaded" });
      const settings = appWindow(appPage, "settings");
      await expect(settings.getByText(/^Chrome \/ Person 1 · 1 site(?: ·|$)/)).toBeVisible();
      await settings.getByRole("button", { name: "Remove imported logins" }).click();
      const confirm = appPage.getByRole("dialog", { name: "Remove imported logins?" });
      await confirm.getByRole("button", { name: "Remove imported logins" }).click();
      await expect(confirm).toHaveCount(0);
      await expect(settings.getByRole("button", { name: "Import from Chrome" })).toBeVisible();

      const { browser } = await openStart(appPage, runtime);
      await visit(browser, account("127.0.0.1"));
      await browserPageOnScreen(browser, signedOut);
    });

    // Login import E2E-004
    test("lets the agent continue when the operator answers a sign-in with Chrome", async ({
      appPage,
      runtime,
    }) => {
      const workspaceId = await openProject(appPage, runtime);
      const agent = await startAgent(appPage, runtime, workspaceId, shopper);
      const tabId = await agent.open(account("127.0.0.1"));
      const signIn = await agent.call("wait", {
        tab_id: tabId,
        text: "Sign in",
        timeout_ms: 8_000,
      });
      expect(toolOutput(signIn)).toMatchObject({ matched: true });

      const answer = agent.call("request_login", {
        tab_id: tabId,
        reason: "It checks the last order",
      });
      const request = agent.window.getByRole("region", {
        name: /needs you to sign in to 127\.0\.0\.1/,
      });
      await request.getByRole("button", { name: "Import from Chrome" }).click();
      expect(toolOutput<{ outcome: string }>(await answer).outcome).toBe("completed");
      const work = await agent.call("wait", {
        tab_id: tabId,
        text: "Your orders",
        timeout_ms: 8_000,
      });
      expect(toolOutput(work)).toMatchObject({ matched: true });
    });
  });
});

// S1 owns the stream handshake, canvas density and page coordinates.
test.describe("Streamed browser scale", () => {
  test("paints at the display density and sends corner clicks in CSS pixels", async ({
    appPage,
    runtime,
  }, testInfo) => {
    await ensureProjectWorkspace(appPage, runtime);
    const dpr = testInfo.project.use.deviceScaleFactor ?? 1;
    const viewport = { mode: "freeform", width: 640, height: 320 };
    const control = {
      owner: "human:operator",
      epoch: 1,
      devtools: false,
      draining: false,
      annotating: false,
    };
    const data = await appPage.evaluate(
      ({ viewport, dpr }) => {
        const frame = document.createElement("canvas");
        frame.width = viewport.width * dpr;
        frame.height = viewport.height * dpr;
        const ctx = frame.getContext("2d");
        if (!ctx) throw new Error("Cannot create the browser fixture.");
        ctx.fillStyle = "white";
        ctx.fillRect(0, 0, frame.width, frame.height);
        return frame.toDataURL("image/jpeg").split(",")[1] ?? "";
      },
      { viewport, dpr }
    );
    const jpeg = Buffer.from(data, "base64");
    const clicks: { x: number; y: number }[] = [];
    const fourthClick = createDeferred<void>();
    const firstDisplay = createDeferred<{ dpr: number; theme?: string }>();
    await appPage.route(/\/browsers\/brw_stream(?:\?.*)?$/, route =>
      route.fulfill({
        json: browserTabFixture({
          tab_id: "brw_stream",
          title: "Stream",
          url: "https://shop.example/",
          control,
          viewport,
          scale: dpr,
        }),
      })
    );
    await appPage.route(/\/browsers\/brw_stream\/attach-ticket(?:\?.*)?$/, route =>
      route.fulfill({
        json: {
          ticket: "stream",
          mode: "operate",
          expires_at: new Date(Date.now() + 60000).toISOString(),
        },
      })
    );
    type Size = { width: number; height: number };
    let requested: Size | undefined;
    let received: Size | undefined;
    await appPage.routeWebSocket(/\/browsers\/brw_stream\/stream\?/, socket => {
      const sent: (Size | undefined)[] = [];
      const frame = () => {
        sent.push(requested);
        socket.send(JSON.stringify({ type: "frame_meta", revision: 1, generation: 1, scale: dpr }));
        socket.send(jpeg);
      };
      socket.onMessage(raw => {
        const message = JSON.parse(raw.toString()) as {
          type: string;
          action?: string;
          dpr: number;
          css_width: number;
          css_height: number;
          theme?: string;
          x: number;
          y: number;
        };
        if (message.type === "ack") received = sent.shift();
        if (message.type === "display") {
          requested = { width: message.css_width, height: message.css_height };
          firstDisplay.resolve(message);
          frame();
        }
        if (message.type === "resume") frame();
        if (message.type === "mouse" && message.action === "mousePressed") {
          clicks.push({ x: message.x, y: message.y });
          if (clicks.length === 4) fourthClick.resolve();
        }
      });
      socket.send(
        JSON.stringify({ type: "control", ...control, features: ["display", "frame_meta"] })
      );
      socket.send(JSON.stringify({ type: "viewport", viewport, revision: 1, scale: dpr }));
    });
    await appPage.goto(runtime.url("/browser/brw_stream"), { waitUntil: "domcontentloaded" });
    await completeOnboardingIfPrompted(appPage);
    const canvas = appWindow(appPage, "browser").getByLabel("Browser page", { exact: true });
    await expect(canvas).toHaveAttribute("tabindex", "0");
    const display = await firstDisplay.promise;
    expect(display.dpr).toBe(dpr);
    expect(display.theme).toBe(await appPage.locator("html").getAttribute("data-theme"));
    // The Browser ignores clicks from a size change until it paints a frame of the new size.
    await expect
      .poll(async () => {
        const area = await canvas.evaluate(element => {
          const { width, height } = element.getBoundingClientRect();
          const parent = element.parentElement?.getBoundingClientRect();
          return (
            element instanceof HTMLCanvasElement &&
            // An acknowledgment comes before the paint. The page takes input after it.
            element.tabIndex === 0 &&
            element.width === Math.round(width * window.devicePixelRatio) &&
            element.height === Math.round(height * window.devicePixelRatio) &&
            parent && { width: parent.width, height: parent.height }
          );
        });
        return (
          !!area &&
          !!received &&
          received === requested &&
          Math.abs(received.width - area.width) < 1 &&
          Math.abs(received.height - area.height) < 1
        );
      })
      .toBe(true);
    const box = await canvas.boundingBox();
    if (!box) throw new Error("The browser canvas has no bounds.");
    for (const [x, y] of [
      [0, 0],
      [1, 0],
      [1, 1],
      [0, 1],
    ] as const) {
      await canvas.click({ position: { x: x ? box.width - 2 : 2, y: y ? box.height - 2 : 2 } });
    }
    await fourthClick.promise;
    expect(
      clicks.map(({ x, y }) => [Math.round(x / viewport.width), Math.round(y / viewport.height)])
    ).toEqual([
      [0, 0],
      [1, 0],
      [1, 1],
      [0, 1],
    ]);
    for (const { x, y } of clicks) {
      expect(Math.min(x, viewport.width - 1 - x)).toBeLessThan(12);
      expect(Math.min(y, viewport.height - 1 - y)).toBeLessThan(12);
    }
  });
});

// These cases measure and use a real stream. The title also selects them for the density 2 project.
test.describe("Streamed browser scale and motion", () => {
  const blue = "#1d4ed8";
  const green = "#15803d";
  let site: BrowserTestSite;

  // The first page of a run also starts Chromium.
  test.describe.configure({ timeout: 180_000 });
  test.use({
    runtimeOptions: {
      chromium: true,
      env: { ...process.env, COMPOZY_INTERNAL_BROWSER_STREAM_TRACE: "1" },
    },
  });
  test.beforeEach(async () => {
    site = await startBrowserTestSite();
  });
  test.afterEach(() => site.close());

  async function projectBrowsers(appPage: Page, runtime: BrowserRuntime) {
    await ensureProjectWorkspace(appPage, runtime);
    if (!runtime.paths) throw new Error("A streamed page requires a launch-mode runtime.");
    const { id: workspaceId } = await runtime.resolveWorkspace(runtime.paths.workspaceDir);
    const browsers = `/api/workspaces/${encodeURIComponent(workspaceId)}/browsers`;
    /** Opens the page of the site in the Browser window. The result is its tab. */
    const show = async (pathname: string) => {
      const { tab_id } = await runtime.requestJSON<{ tab_id: string }>(browsers, {
        method: "POST",
        body: JSON.stringify({ url: site.url(pathname) }),
      });
      await appPage.goto(runtime.url(`/browser/${tab_id}`), { waitUntil: "domcontentloaded" });
      await completeOnboardingIfPrompted(appPage);
      return tab_id;
    };
    return { workspaceId, browsers, show, daemonLog: runtime.paths.daemonLog };
  }

  /** The size of the page on the display. */
  const devicePixels = (page: Locator) =>
    page.evaluate(element => {
      const { width, height } = element.getBoundingClientRect();
      return { width: width * devicePixelRatio, height: height * devicePixelRatio };
    });

  // E2E-001 of Browser Quality (US-001). The canvas can scale a small picture, so this reads the
  // pictures and not the canvas.
  test.describe("page of an agent", () => {
    const agentName = "browser-shopper";
    test.use({ runtimeOptions: browserAgentRuntimeOptions(agentName) });

    test("has the density of the display before and during a scroll", async ({
      appPage,
      runtime,
    }) => {
      const { workspaceId } = await projectBrowsers(appPage, runtime);
      await installStreamTrace(appPage);
      site.serve("/report", streamTracePage(green));
      const agent = await startBrowserAgent(appPage, runtime, workspaceId, agentName);
      try {
        await agent.open(site.url("/report"));
        await agent.window.getByRole("button", { name: /^Browser, 1 tab/ }).click();
        const browser = sessionBrowser(appPage, workspaceId, agent.sessionId);
        const page = await browserPageOnScreen(browser, green);
        const pane = await devicePixels(page);
        const picture = await lastPaintedPicture(appPage);
        expect(Math.abs((picture?.width ?? 0) - pane.width)).toBeLessThanOrEqual(2);
        expect(Math.abs((picture?.height ?? 0) - pane.height)).toBeLessThanOrEqual(2);

        const { painted, pictureWidth } = await traceReferenceScroll(appPage);
        expect(painted).toBeGreaterThan(0);
        expect(pictureWidth).toEqual({ min: picture?.width, max: picture?.width });
      } finally {
        await agent.close();
      }
    });
  });

  // E2E-002 of Browser Quality (US-003.EC-4).
  test("keeps the last picture while the stream connects again", async ({ appPage, runtime }) => {
    const { show } = await projectBrowsers(appPage, runtime);
    const paint = `document.body.style.background='${blue}'`;
    site.serve("/lost", browserRowPage(green, `<button onclick="${paint}">Blue</button>`));
    let dropStream: (() => Promise<void>) | undefined;
    await appPage.routeWebSocket(/\/browsers\/[^/]+\/stream\?/, stream => {
      const daemon = stream.connectToServer();
      dropStream = async () => {
        await daemon.close();
        await stream.close();
      };
    });
    await show("/lost");
    const browser = appWindow(appPage, "browser");
    await browserPageOnScreen(browser, green);

    const link = createDeferred<void>();
    await appPage.route(/\/browsers\/[^/]+\/attach-ticket(?:\?.*)?$/, async route => {
      await link.promise;
      await route.continue();
    });
    if (!dropStream) throw new Error("The Browser has no stream.");
    await dropStream();
    await expect(browser.getByText("Reconnecting…")).toBeVisible();
    // The picture stays and takes no input, as under the control of an agent.
    await browserPageOnScreen(browser, green, { agentControl: true });

    link.resolve();
    const page = await browserPageOnScreen(browser, green);
    await expect(browser.getByText("Reconnecting…")).toHaveCount(0);
    await clickBrowserRow(page, 0);
    await browserPageOnScreen(browser, blue);
  });

  // E2E-003 of Browser Quality (US-004).
  test("keeps a picture on the canvas while a split changes its size", async ({
    appPage,
    runtime,
  }) => {
    await appPage.setViewportSize({ width: 1440, height: 900 });
    const { workspaceId, show } = await projectBrowsers(appPage, runtime);
    site.serve("/split", browserRowPage(green));
    await show("/split");
    const browser = appWindow(appPage, "browser");
    await browserPageOnScreen(browser, green);
    const browserId = await windowID(browser);
    const [agentsId] = await openFixtureWindows(runtime, workspaceId, ["agents"]);
    if (!agentsId) throw new Error("The split needs a second window.");
    await splitWindowBeside(runtime, workspaceId, agentsId, browserId, "right");
    await showTab(appPage, runtime, workspaceId, browserId);
    const page = await browserPageOnScreen(browser, green);
    const pictureSize = () =>
      page.evaluate(element => {
        if (!(element instanceof HTMLCanvasElement)) throw new Error("The page has no canvas.");
        return {
          width: element.width / devicePixelRatio,
          height: element.height / devicePixelRatio,
        };
      });
    const before = await pictureSize();

    const seam = appPage.locator('[data-slot="os-split-seam"][role="separator"]:visible');
    const from = await boxCenter(seam);
    await startPointerDrag(appPage, from);
    const drag = page.evaluate(async element => {
      let held = true;
      const release = () => {
        held = false;
      };
      window.addEventListener("pointerup", release, { capture: true, once: true });
      let frames = 0;
      let blank = 0;
      while (held) {
        await new Promise(resolve => requestAnimationFrame(resolve));
        if (!(element instanceof HTMLCanvasElement)) throw new Error("The page has no canvas.");
        const context = element.getContext("2d");
        const pixel = context?.getImageData(element.width / 2, element.height - 4, 1, 1).data;
        frames++;
        // The page is green, and an empty canvas is black.
        if (!pixel || (pixel[1] ?? 0) < 64) blank++;
      }
      return { frames, blank };
    });
    // The pane gets smaller, then larger than at the start.
    await movePointer(appPage, { x: from.x - 200, y: from.y });
    await movePointer(appPage, { x: from.x + 150, y: from.y });
    await appPage.mouse.up();
    const { frames, blank } = await drag;
    expect(frames).toBeGreaterThan(0);
    expect(blank).toBe(0);

    await browserPageOnScreen(browser, green);
    await expect
      .poll(async () => {
        const [picture, box] = await Promise.all([pictureSize(), page.boundingBox()]);
        return (
          !!box &&
          picture.width > before.width + 100 &&
          Math.abs(picture.width - box.width) <= 2 &&
          Math.abs(picture.height - box.height) <= 2
        );
      })
      .toBe(true);
  });

  test("keeps annotation tools open after the pointer leaves the page on each link", async ({
    appPage,
    runtime,
  }) => {
    const { show } = await projectBrowsers(appPage, runtime);
    await installStreamTrace(appPage);
    // A frame from the preceding tab must not satisfy the next page's color check.
    for (const [name, color, conditions] of [
      ["local", green, {}],
      ["link-120ms-20mbit", blue, { latencyMs: 60, megabitsPerSecond: 20 }],
    ] as const) {
      await test.step(name, async () => {
        const path = `/${name}`;
        site.serve(path, browserRowPage(color, '<button style="height:90vh">Review</button>'));
        await setStreamConditions(appPage, conditions);
        await show(path);
        const browser = appWindow(appPage, "browser");
        const page = await browserPageOnScreen(browser, color);
        await page.hover();
        await browser.getByRole("button", { name: "Annotate", exact: true }).click();
        const tools = appPage.getByRole("complementary", { name: "Annotation tools" });
        const comment = tools.getByRole("textbox", { name: "Comment", exact: true });
        await comment.fill("Check the total");
        await browser.getByRole("img", { name: "Visual annotation" }).click();
        await expect(tools).toContainText("1 element");
        await expect(comment).toHaveValue("Check the total");
        await tools.getByRole("button", { name: "Cancel annotation", exact: true }).click();
        await expect(tools).toHaveCount(0);
      });
    }
  });

  // E2E-014 of Browser Quality. The times are a report, because CI runners share their CPU.
  test("paints a reference scroll to its last state on each link", async ({
    appPage,
    runtime,
  }, testInfo) => {
    const { browsers, show, daemonLog } = await projectBrowsers(appPage, runtime);
    await installStreamTrace(appPage);
    const slowLink = "link-120ms-20mbit";
    const runs = [
      { name: "local", conditions: {} },
      { name: slowLink, conditions: { latencyMs: 60, megabitsPerSecond: 20 } },
      { name: "slow-decode", conditions: { decodeMs: 60 } },
      { name: "two-viewers", conditions: {}, watched: true },
    ];
    const reports: Record<string, StreamTraceReport & ReturnType<typeof castTrace>> = {};
    for (const { name, conditions, watched = false } of runs) {
      await test.step(name, async () => {
        const pathname = `/${name}`;
        site.serve(pathname, streamTracePage(green));
        await setStreamConditions(appPage, conditions);
        const tab_id = await show(pathname);
        const page = await browserPageOnScreen(appWindow(appPage, "browser"), green);
        if (watched) {
          const stream = `${browsers}/${encodeURIComponent(tab_id)}`;
          const { ticket } = await runtime.requestJSON<{ ticket: string }>(
            `${stream}/attach-ticket`,
            { method: "POST", body: JSON.stringify({ mode: "read" }) }
          );
          await watchStream(appPage, `${stream}/stream?ticket=${encodeURIComponent(ticket)}`);
        }
        const before = site.requests().length;
        const report = await traceReferenceScroll(appPage);
        expect(report.painted).toBeGreaterThan(0);
        // Only a late link can reduce the density. The check is soft, so the report stays complete.
        if (name !== slowLink) {
          const { width } = await devicePixels(page);
          expect.soft(Math.abs(report.pictureWidth.min - width)).toBeLessThanOrEqual(2);
          expect.soft(Math.abs(report.pictureWidth.max - width)).toBeLessThanOrEqual(2);
        }
        // The page itself names its last state, and the last picture must show it.
        const pageStep = () =>
          site
            .requests()
            .slice(before)
            .filter(url => url.startsWith("/scrolled?"))
            .map(url => Number(new URL(url, site.url("/")).searchParams.get("step")))
            .at(-1) ?? 0;
        await expect.poll(pageStep).toBeGreaterThan(0);
        await expect
          .poll(async () => (await lastPaintedPicture(appPage))?.step === pageStep())
          .toBe(true);
        if (watched) expect(await watchedPictures(appPage)).toBeGreaterThan(0);
        reports[name] = {
          ...report,
          ...castTrace(await readFile(daemonLog, "utf8"), tab_id, report),
        };
      });
    }
    const path = testInfo.outputPath("browser-stream-trace.json");
    const density = testInfo.project.use.deviceScaleFactor ?? 1;
    await writeFile(path, JSON.stringify({ density, runs: reports }, null, 2));
    await testInfo.attach("browser-stream-trace", { path, contentType: "application/json" });
  });
});
