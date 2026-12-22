import type { Page } from "@playwright/test";

import {
  browserAgentRuntimeOptions,
  browserStripTab,
  sessionBrowser,
  startBrowserAgent,
  startBrowserTestSite,
  toolOutput,
  type BrowserAgent,
  type BrowserAgentSession,
  type BrowserTestSite,
} from "../fixtures/browser-agent";
import { appWindow, sessionWindow } from "../fixtures/os-navigation";
import { createNamedSessionForAgent } from "../fixtures/os-shell-helpers";
import {
  nodeWindowIds,
  showTab,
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
import {
  browserTabFixture,
  browserTabPageFixture,
} from "@/systems/browser/mocks/browser-wire-fixtures";
import { createDeferred } from "@/test/event-recorder";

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

// S5 owns the tab strip and its groups. The daemon suites own what a close and a reopen store.
test.describe("Browser tab groups", () => {
  // E2E-004
  test("collapses a subagent's group, closes one, and returns its last page with the keyboard", async ({
    appPage,
    runtime,
  }) => {
    await ensureProjectWorkspace(appPage, runtime);
    const page = (id: string, title: string, label: string, order: number) =>
      browserTabFixture({
        tab_id: "brw_" + id,
        title,
        url: "https://shop.example/" + id,
        group: { key: "agent:" + label, label, color: order, order },
        origin: { creator_kind: "agent", background: true },
        viewer: { can_drive: true, driving: false, can_close: true },
        state: "ready",
      });
    let open = [
      page("cart", "Cart", "Checkout reviewer", 1),
      page("receipt", "Receipt", "Checkout reviewer", 1),
      page("contrast", "Contrast", "Accessibility reviewer", 2),
      page("focus", "Focus order", "Accessibility reviewer", 2),
    ];
    let closed: typeof open = [];
    const closeRequests: unknown[] = [];
    await appPage.route(/\/browsers(?:\?.*)?$/, route => {
      const wantsClosed = new URL(route.request().url()).searchParams.get("closed") === "true";
      return route.fulfill({ json: browserTabPageFixture(wantsClosed ? closed : open) });
    });
    await appPage.route(/\/browsers\/brw_[a-z]+(?:\?.*)?$/, route => {
      const tab = open.find(({ tab_id }) => route.request().url().includes(tab_id));
      return tab ? route.fulfill({ json: tab }) : route.fallback();
    });
    await appPage.route(/\/browser-close(?:\?.*)?$/, route => {
      const body = route.request().postDataJSON() as { tabs: { tab_id: string }[] };
      closeRequests.push(body);
      const ids = new Set(body.tabs.map(({ tab_id }) => tab_id));
      const closed_at = new Date().toISOString();
      closed = open.filter(({ tab_id }) => ids.has(tab_id)).map(tab => ({ ...tab, closed_at }));
      open = open.filter(({ tab_id }) => !ids.has(tab_id));
      return route.fulfill({ json: { closed: [...ids], failed: [] } });
    });
    await appPage.route(/\/browser-reopen(?:\?.*)?$/, route => {
      const last = closed.pop();
      if (!last) throw new Error("The strip asked for a tab that is not closed.");
      const tab = { ...last, life: last.life + 1, closed_at: undefined };
      open = [...open, tab];
      return route.fulfill({ json: tab });
    });
    await appPage.goto(runtime.url("/browser"), { waitUntil: "domcontentloaded" });
    await completeOnboardingIfPrompted(appPage);
    const browser = appWindow(appPage, "browser");
    const strip = browser.locator('[data-slot="tab-strip"]');
    const groups = strip.getByRole("group");
    await expect(groups).toHaveCount(2, { timeout: 20_000 });

    const reviewer = strip.getByRole("button", { name: "Checkout reviewer, 2 tabs" });
    await reviewer.click();
    await expect(reviewer).toHaveAttribute("aria-expanded", "false");
    await expect(strip.getByRole("tab")).toHaveCount(2);

    await strip
      .getByRole("button", { name: "Accessibility reviewer, 2 tabs" })
      .click({ button: "right" });
    await appPage.getByRole("menuitem", { name: "Close group" }).click();
    await expect(groups).toHaveCount(1);
    await expect(appPage.getByRole("dialog")).toHaveCount(0);
    expect(closeRequests).toEqual([
      {
        tabs: [
          { tab_id: "brw_contrast", life: 1 },
          { tab_id: "brw_focus", life: 1 },
        ],
      },
    ]);

    await appPage.keyboard.press("ControlOrMeta+Shift+T");
    await expect(
      strip.getByRole("button", { name: "Accessibility reviewer, 1 tab", exact: true })
    ).toBeVisible();
    await expect(strip.getByRole("tab", { name: /^Focus order/ })).toHaveAttribute(
      "aria-selected",
      "true"
    );
    await expect(reviewer).toHaveAttribute("aria-expanded", "false");
  });
});

// These cases own the window of a session's Browser, with real agents, pages and layouts.
test.describe("Browser of a session", () => {
  const shopper = "browser-shopper";
  const reviewer = "browser-reviewer";
  let site: BrowserTestSite;
  let agents: BrowserAgent[] = [];

  // The first page of a run also starts Chromium.
  test.describe.configure({ timeout: 180_000 });
  test.use({ runtimeOptions: browserAgentRuntimeOptions(shopper, reviewer) });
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
    await appPage.routeWebSocket(/\/browsers\/brw_stream\/stream\?/, socket => {
      const frame = () => {
        socket.send(JSON.stringify({ type: "frame_meta", revision: 1, generation: 1, scale: dpr }));
        socket.send(jpeg);
      };
      socket.onMessage(raw => {
        const message = JSON.parse(raw.toString()) as {
          type: string;
          action?: string;
          dpr: number;
          theme?: string;
          x: number;
          y: number;
        };
        if (message.type === "display") {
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
    await expect
      .poll(() =>
        canvas.evaluate(element => {
          if (!(element instanceof HTMLCanvasElement)) return false;
          const { width, height } = element.getBoundingClientRect();
          return (
            element.width === Math.round(width * window.devicePixelRatio) &&
            element.height === Math.round(height * window.devicePixelRatio)
          );
        })
      )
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
