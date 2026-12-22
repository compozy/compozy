import type { Page, Route } from "@playwright/test";

import {
  browserPageOnScreen,
  browserRowPage,
  browserStripTab,
  clickBrowserRow,
  sessionBrowser,
  startBrowserTestSite,
  toolOutput,
  type BrowserTestSite,
} from "../fixtures/browser-agent";
import { appWindow, openAppWindow } from "../fixtures/os-navigation";
import { openPeerPage } from "../fixtures/os-shell-helpers";
import type { BrowserRuntime } from "../fixtures/runtime";
import { profilesOperatorSelectors } from "../fixtures/selectors";
import { createDeferred } from "@/test/event-recorder";

import {
  addressField,
  browserClient,
  closeNotice,
  closeToast,
  closeWithButton,
  expectPicture,
  expectQuiet,
  groupColor,
  noteField,
  openProject,
  openStart,
  selectPage,
  setBrowserSettings,
  showPage,
  startRow,
  stripGroups,
  stripOrder,
  stripTab,
  stripTabs,
  typeInPage,
} from "./browser-steps";
import {
  browserSubagentRuntimeOptions,
  startDelegatingAgent,
  type DelegatingAgent,
} from "./browser-subagent";
import { expect, test } from "./walk";

// Web E2E-004 and E2E-005 prove one close with ×, the last page with the keyboard, two reopens and
// the group menu with fixture pages. These walks have the other steps, on real pages.
const blue = "#1d4ed8";
const green = "#15803d";
const purple = "#7e22ce";
const shopper = "close-shopper";
const checkout = "close-checkout";
const contrast = "close-contrast";
const closeKeys = "ControlOrMeta+w";
const reopenKeys = "ControlOrMeta+Shift+T";
const oneClose = /\/browsers\/brw_[0-9a-z]+(?:\?.*)?$/;
const manyCloses = /\/browser-close(?:\?.*)?$/;

const actionLimit = 60_000;

let site: BrowserTestSite;
let agent: DelegatingAgent | undefined;

test.use({
  runtimeOptions: browserSubagentRuntimeOptions({
    parents: [shopper],
    workers: [checkout, contrast],
  }),
});
test.beforeEach(async ({ appPage }) => {
  agent = undefined;
  // Without a limit, one action that cannot occur uses all the time of its test.
  appPage.setDefaultTimeout(actionLimit);
  site = await startBrowserTestSite();
  site.serve("/note", browserRowPage(purple, noteField));
  site.serve("/cart", browserRowPage(blue));
  site.serve("/orders", browserRowPage(green));
});
test.afterEach(async () => {
  await agent?.close();
  await site.close();
});

/** Opens the operator's pages in the workspace Browser and shows the first one. */
async function openPages(page: Page, runtime: BrowserRuntime, ...pathnames: string[]) {
  const client = browserClient(runtime, await openProject(page, runtime));
  const ids: string[] = [];
  for (const pathname of pathnames) ids.push(await client.open(site.url(pathname)));
  const browser = await showPage(page, runtime, ids[0] ?? "");
  await expect(stripTabs(browser)).toHaveCount(ids.length);
  return { browser, client, ids };
}

async function openAgentSession(page: Page, runtime: BrowserRuntime) {
  const workspaceId = await openProject(page, runtime);
  agent = await startDelegatingAgent(page, runtime, workspaceId, shopper, "Review the shop");
  return {
    agent,
    browser: sessionBrowser(page, workspaceId, agent.sessionId),
    client: browserClient(runtime, workspaceId),
    workspaceId,
  };
}

/** Counts what this client asks the daemon to close. */
function closeRequests(page: Page) {
  const requests: string[] = [];
  page.on("request", request => {
    const { pathname } = new URL(request.url());
    if (request.method() === "DELETE" && oneClose.test(pathname)) requests.push(pathname);
    if (request.method() === "POST" && manyCloses.test(pathname)) requests.push(pathname);
  });
  return requests;
}

const refuse = (route: Route) =>
  route.fulfill({
    status: 500,
    json: { error: { code: "internal_error", message: "The daemon could not save the close." } },
  });

/** Answers the next closes of one page with HTTP 500. */
async function refuseCloses(page: Page, tabId: string) {
  let refused = 0;
  const pattern = new RegExp(`/browsers/${tabId}(?:\\?.*)?$`);
  const handler = (route: Route) => {
    if (route.request().method() !== "DELETE") return route.fallback();
    refused += 1;
    return refuse(route);
  };
  await page.route(pattern, handler);
  return { count: () => refused, stop: () => page.unroute(pattern, handler) };
}

test("one page with the shortcut and from Start", async ({ appPage, runtime, walk }) => {
  const { browser, client, ids } = await openPages(
    appPage,
    runtime,
    "/cart",
    "/note",
    "/orders",
    "/stock"
  );
  const [cart = "", note = "", , stock = ""] = ids;
  await selectPage(browser, note);
  await typeInPage(browser, client, { tabId: note, color: purple, text: "lamp" });
  await expect(browserStripTab(browser, note)).toContainText("Note lamp");
  await selectPage(browser, cart);
  const requests = closeRequests(appPage);

  await appPage.keyboard.press(closeKeys);
  await walk.observe(
    "2–3",
    "The first page closes with no question, and the next page has its form text",
    appPage,
    async () => {
      await expect(browserStripTab(browser, cart)).toHaveCount(0);
      await expect(stripTab(browser, note)).toHaveAttribute("aria-selected", "true");
      await browserPageOnScreen(browser, purple);
      await expect(browserStripTab(browser, note)).toContainText("Note lamp");
      await expectQuiet(appPage);
    }
  );

  await openStart(browser);
  const row = startRow(browser, "orders");
  await row.hover();
  await row.getByRole("button", { name: "Close tab" }).click();
  await walk.observe(
    "4",
    "Close tab in a row of Start removes only that page, with no question",
    appPage,
    async () => {
      await expect(row).toHaveCount(0);
      expect(await stripOrder(browser)).toEqual([note, stock]);
      await expectQuiet(appPage);
    }
  );

  const before = requests.length;
  await startRow(browser, "stock").hover();
  // Two clicks arrive before the row can leave the screen.
  await startRow(browser, "stock")
    .getByRole("button", { name: "Close tab" })
    .evaluate((button: HTMLElement) => {
      button.click();
      button.click();
    });
  await walk.observe(
    "5",
    "Two rapid closes of one page end it once, with no error",
    appPage,
    async () => {
      await expect.poll(async () => client.find(stock)).toBeUndefined();
      await expectQuiet(appPage);
      expect(new Set(requests.slice(before)).size).toBe(1);
      expect((await client.list()).map(tab => tab.tab_id)).toEqual([note]);
    }
  );
});

test("a page in each state with the shortcut", async ({ appPage, runtime, walk }) => {
  site.serve(
    "/draft",
    browserRowPage(
      blue,
      noteField,
      `<script>addEventListener("beforeunload", event => { event.preventDefault(); event.returnValue = "Leave?"; })</script>`
    )
  );
  const slow = createDeferred<string>();
  site.serve("/slow", slow.promise);
  const { agent: shop, browser, client } = await openAgentSession(appPage, runtime);
  const last = await shop.open(site.url("/orders"));
  const loading = await shop.open(site.url("/cart"));
  const draft = await shop.open(site.url("/draft"));
  const login = await shop.open(site.url("/login"));
  const waited = await shop.open(site.url("/stock"));
  await shop.window.getByRole("button", { name: /^Browser, 5 tabs/ }).click();
  await expect(stripTabs(browser)).toHaveCount(5);

  const expectClosedByOperator = (result: Awaited<ReturnType<typeof shop.call>>) => {
    expect(result).toMatchObject({
      isError: true,
      structuredContent: { reason: "closed_by_user" },
    });
    expect(JSON.stringify(result.content)).toContain("browser_tab_not_found");
  };
  const closesNow = async (tabId: string) => {
    await expect(browserStripTab(browser, tabId)).toHaveCount(0);
    await expect.poll(async () => client.find(tabId)).toBeUndefined();
    await expectQuiet(appPage);
    await expectPicture(browser);
  };

  await selectPage(browser, waited);
  toolOutput(await shop.call("control", { tab_id: waited, action: "take" }));
  const wait = shop.call("wait", { tab_id: waited, text: "In stock", timeout_ms: 45_000 });
  await expect(stripTab(browser, waited)).toHaveAccessibleName(/In use/);
  await appPage.keyboard.press(closeKeys);
  await walk.observe("6 · agent", "A page that an agent controls closes at once", appPage, () =>
    closesNow(waited)
  );
  await walk.observe(
    "7",
    "The next call of the agent says that the operator closed the page",
    appPage,
    async () => {
      expectClosedByOperator(await shop.call("wait", { tab_id: waited, text: "In stock" }));
    }
  );
  await walk.observe(
    "7 · open call",
    "The call that was open when the page closed ends with the same reason",
    appPage,
    async () => {
      expectClosedByOperator(await wait);
    }
  );

  await selectPage(browser, login);
  const request = shop.call("request_login", { tab_id: login, reason: "It compares the orders" });
  await expect(browser.getByRole("button", { name: "Done signing in" })).toBeVisible();
  await stripTab(browser, login).click();
  await appPage.keyboard.press(closeKeys);
  await walk.observe(
    "6 and 8 · sign-in",
    "A page with a pending sign-in closes at once, and the request ends with tab_closed. The conversation keeps only a notice",
    appPage,
    async () => {
      await closesNow(login);
      expect(JSON.stringify(await request)).toContain("tab_closed");
      const notice = shop.window.locator('[data-slot="session-sign-in-list"]');
      await expect(notice).toContainText("The tab closed.");
      await expect(notice.getByRole("button", { name: "Done signing in" })).toHaveCount(0);
      await expect(notice.getByRole("button", { name: "Dismiss" })).toBeVisible();
    }
  );

  await selectPage(browser, draft);
  await typeInPage(browser, client, { tabId: draft, color: blue, text: "lamp" });
  await expect(browserStripTab(browser, draft)).toContainText("Note lamp");
  await appPage.keyboard.press(closeKeys);
  await walk.observe(
    "6 · leave site?",
    "A page that asks before it unloads closes at once, with no dialog",
    appPage,
    () => closesNow(draft)
  );

  await selectPage(browser, loading);
  await addressField(browser).fill(site.url("/slow"));
  await addressField(browser).press("Enter");
  await expect(browser.getByRole("button", { name: "Stop", exact: true })).toBeVisible();
  await stripTab(browser, loading).click();
  await appPage.keyboard.press(closeKeys);
  await walk.observe("6 · loading", "A page that loads closes at once", appPage, () =>
    closesNow(loading)
  );
  slow.resolve("");

  await setBrowserSettings(runtime, { idle_tab_timeout: "10s" });
  const asleep = await shop.open(site.url("/receipt"));
  await selectPage(browser, last);
  await expect
    .poll(async () => (await client.find(asleep))?.state, { timeout: 45_000 })
    .toBe("dormant");
  // The choice of a page wakes it, so the close comes while the page returns.
  await stripTab(browser, asleep).click();
  await appPage.keyboard.press(closeKeys);
  await walk.observe("6 · asleep", "A page that was asleep closes at once", appPage, () =>
    closesNow(asleep)
  );
});

test("idle pages and all pages from Start", async ({ appPage, runtime, walk }) => {
  const { browser, client, ids } = await openPages(appPage, runtime, "/cart", "/orders");
  await openStart(browser);
  await setBrowserSettings(runtime, { idle_tab_timeout: "10s" });
  await expect
    .poll(async () => (await client.list()).map(tab => tab.state), { timeout: 45_000 })
    .toEqual(["dormant", "dormant"]);
  await setBrowserSettings(runtime, { idle_tab_timeout: "30m" });
  const awake = await client.open(site.url("/note"));
  await expect(browser.getByRole("heading", { name: "3 open tabs" })).toBeVisible();
  await browser.getByRole("button", { name: "Close idle tabs" }).click();
  await walk.observe(
    "9",
    "Close idle tabs closes the two pages that are asleep, and keeps the page that is awake",
    appPage,
    async () => {
      await expect.poll(async () => (await client.list()).map(tab => tab.tab_id)).toEqual([awake]);
      await expect(stripTabs(browser)).toHaveCount(1);
      expect((await client.list({ closed: "true" })).map(tab => tab.tab_id).sort()).toEqual(
        [...ids].sort()
      );
      await expectQuiet(appPage);
    }
  );

  await client.open(site.url("/stock"));
  await browser.getByRole("button", { name: "Close all", exact: true }).click();
  await walk.observe(
    "10",
    "Close all closes each page with no question, and Start stays",
    appPage,
    async () => {
      await expect.poll(async () => client.list()).toEqual([]);
      await expect(stripTabs(browser)).toHaveCount(0);
      await expect(addressField(browser)).toBeVisible();
      await expectQuiet(appPage);
    }
  );
});

test("the window, the strip and a second client", async ({
  appPage,
  browser: chromium,
  runtime,
  walk,
}) => {
  const { browser, client, ids } = await openPages(appPage, runtime, "/cart", "/orders");
  const [cart = "", orders = ""] = ids;
  await browser.getByRole("button", { name: "Close window" }).click();
  await expect(browser).toHaveCount(0);
  await openAppWindow(appPage, "Browser", "browser");
  await walk.observe(
    "12",
    "The close of the window keeps both pages, with the same ids",
    appPage,
    async () => {
      expect(await stripOrder(browser)).toEqual([cart, orders]);
      expect((await client.list()).map(tab => tab.tab_id).sort()).toEqual([...ids].sort());
    }
  );

  await selectPage(browser, cart);
  await client.close(cart);
  await walk.observe(
    "14",
    "A second client closes the visible page, and the window shows the next page",
    appPage,
    async () => {
      await expect(browserStripTab(browser, cart)).toHaveCount(0);
      await expect(stripTab(browser, orders)).toHaveAttribute("aria-selected", "true");
      await browserPageOnScreen(browser, green);
      await expectQuiet(appPage);
    }
  );
  await client.close(orders);
  await walk.observe(
    "14 · last page",
    "A second client closes the last page, and the window stays open on Start",
    appPage,
    async () => {
      await expect(stripTabs(browser)).toHaveCount(0);
      await expect(addressField(browser)).toBeVisible();
    }
  );

  const peer = await openPeerPage(chromium, runtime);
  peer.setDefaultTimeout(actionLimit);
  try {
    await peer.goto(runtime.url(`/browser/${cart}`), { waitUntil: "domcontentloaded" });
    const link = appWindow(peer, "browser");
    await walk.observe(
      "15",
      "A link to the closed page says who closed it, and offers Reopen",
      peer,
      async () => {
        await expect(link.getByRole("heading", { name: "You closed this tab" })).toBeVisible();
        await expect(link.getByRole("button", { name: "Reopen", exact: true })).toBeEnabled();
      }
    );
    // Both clients show this window. The trace has only the first client, so record the second here.
    // The view can mount again before its first stream attaches, and then it asks for the page again.
    let attached = false;
    const tickets: { attached: boolean; body: unknown }[] = [];
    peer.on("websocket", socket => {
      if (!new URL(socket.url()).pathname.endsWith(`/browsers/${cart}/stream`)) return;
      socket.on("framereceived", ({ payload }) => {
        // The pictures of the page are binary frames.
        if (typeof payload === "string" && JSON.parse(payload).type === "control") attached = true;
      });
    });
    peer.on("request", request => {
      const { pathname } = new URL(request.url());
      if (request.method() === "POST" && pathname.endsWith(`/browsers/${cart}/attach-ticket`)) {
        tickets.push({ attached, body: request.postDataJSON() });
      }
    });
    await link.getByRole("button", { name: "Reopen", exact: true }).click();
    await walk.observe(
      "15 · Reopen",
      "Reopen returns the page with the same id, in the client that reopens it",
      peer,
      async () => {
        await expect(stripTab(link, cart)).toHaveAttribute("aria-selected", "true");
        await expect(addressField(link)).toHaveValue(site.url("/cart"));
        await expect.poll(async () => (await client.list()).map(tab => tab.tab_id)).toEqual([cart]);
        await browserPageOnScreen(link, blue);
        expect(tickets[0]?.body).toEqual({ mode: "operate", takeover: true });
        expect(attached).toBe(true);
        expect(JSON.stringify(tickets.filter(ticket => ticket.attached))).not.toContain("takeover");
      }
    );
    await walk.observe(
      "15 · other client",
      "The client that did not select Reopen says that the page is in another window",
      appPage,
      async () => {
        await expect(stripTab(browser, cart)).toHaveAttribute("aria-selected", "true");
        await expect(
          browser.getByRole("heading", { name: "This page is in another window" })
        ).toBeVisible();
        await expect(browser.getByRole("button", { name: "Show here" })).toBeEnabled();
      }
    );
  } finally {
    await peer.context().close();
  }

  await showPage(appPage, runtime, cart);
  await expect(addressField(browser)).toHaveValue(site.url("/cart"));
  await closeWithButton(browser, cart);
  await walk.observe(
    "42",
    "× on the last page shows Start, and its address field has the focus",
    appPage,
    async () => {
      await expect(stripTabs(browser)).toHaveCount(0);
      await expect(addressField(browser)).toBeFocused();
    }
  );
});

test("pop-ups that close", async ({ appPage, runtime, walk }) => {
  const daemon = runtime.url("/");
  site.serve(
    "/home",
    browserRowPage(
      blue,
      `<button onclick="window.open('/done')">Done</button>`,
      `<button onclick="window.open('${daemon}')">Blocked</button>`
    )
  );
  site.serve("/done", browserRowPage(green, `<script>setTimeout(() => close(), 3000)</script>`));
  // With the opener in the middle, a window that goes to the next or the first page fails.
  const { browser, client, ids } = await openPages(appPage, runtime, "/orders", "/home", "/note");
  const [, home = ""] = ids;
  await selectPage(browser, home);
  await clickBrowserRow(await browserPageOnScreen(browser, blue), 0);
  await expect(browser.getByRole("tab", { name: /^done/ })).toBeVisible();
  await walk.observe(
    "17",
    "Only the pop-up that closes itself goes away, with no notice, and its opener shows",
    appPage,
    async () => {
      await expect(browser.getByRole("tab", { name: /^done/ })).toHaveCount(0);
      await expect(stripTab(browser, home)).toHaveAttribute("aria-selected", "true");
      await browserPageOnScreen(browser, blue);
      await expect(browser.getByText("This tab closed")).toHaveCount(0);
      await expectQuiet(appPage);
    }
  );

  const known = new Set((await client.list({ closed: "true" })).map(tab => tab.tab_id));
  await clickBrowserRow(await browserPageOnScreen(browser, blue), 1);
  await walk.observe(
    "18",
    "A pop-up to an address that the guard denies closes. Its opener shows, with a mark that names it",
    appPage,
    async () => {
      await expect(stripTab(browser, home)).toHaveAttribute("aria-selected", "true");
      await browser.getByRole("button", { name: "1 pop-up blocked" }).click();
      const menu = appPage.getByRole("menu").filter({ hasText: "1 pop-up blocked" });
      await expect(menu).toContainText(new URL(daemon).host);
      await expect.poll(() => stripOrder(browser)).toEqual(ids);
    }
  );
  await appPage.keyboard.press("Escape");
  const blocked = async () =>
    (await client.list({ closed: "true" })).find(tab => !known.has(tab.tab_id))?.tab_id;
  await expect.poll(blocked).toBeTruthy();
  await appPage.goto(runtime.url(`/browser/${await blocked()}`), { waitUntil: "domcontentloaded" });
  await walk.observe(
    "18 · link",
    "A link to the denied pop-up gives the same reason, and the opener stays open",
    appPage,
    async () => {
      await expect(appWindow(appPage, "browser")).toContainText("The browser blocked this popup.");
      expect((await client.list()).map(tab => tab.tab_id)).toContain(home);
    }
  );
});

test("a close that fails", async ({ appPage, runtime, walk }) => {
  const { browser, client, ids } = await openPages(appPage, runtime, "/cart", "/note", "/orders");
  const [, note = "", orders = ""] = ids;
  await selectPage(browser, note);
  await typeInPage(browser, client, { tabId: note, color: purple, text: "lamp" });
  await expect(browserStripTab(browser, note)).toContainText("Note lamp");
  const refusal = await refuseCloses(appPage, note);
  await appPage.keyboard.press(closeKeys);
  const notice = closeNotice(browser);
  await walk.observe(
    "19–20",
    "The page returns to its place with one message that names it and offers another try",
    appPage,
    async () => {
      await expect(notice).toHaveCount(1);
      await expect(notice).toHaveText("Note lamp could not close.");
      await expect.poll(() => stripOrder(browser)).toEqual(ids);
      await expect(browser.getByRole("button", { name: "Try again" })).toBeEnabled();
      await expect(closeToast(appPage)).toHaveCount(0);
    }
  );
  await selectPage(browser, note);
  await walk.observe(
    "19 · form text",
    "The page that returned has its form text",
    appPage,
    async () => {
      await browserPageOnScreen(browser, purple);
      await expect(browserStripTab(browser, note)).toContainText("Note lamp");
    }
  );

  await browser.getByRole("button", { name: "Try again" }).click();
  await expect.poll(refusal.count).toBe(2);
  await expect(notice).toHaveCount(1);
  await browser.getByRole("button", { name: "Dismiss notice" }).click();
  await selectPage(browser, orders);
  await selectPage(browser, note);
  await walk.observe(
    "21",
    "After a second failure, the dismissed message does not return and the page stays open",
    appPage,
    async () => {
      await expect(notice).toHaveCount(0);
      expect(await stripOrder(browser)).toEqual(ids);
      expect(await client.find(note)).toBeDefined();
    }
  );

  await appPage.keyboard.press(closeKeys);
  await expect(notice).toHaveCount(1);
  await refusal.stop();
  await browser.getByRole("button", { name: "Try again" }).click();
  await walk.observe(
    "20 · another try",
    "The page closes when the daemon accepts the request, and the message goes",
    appPage,
    async () => {
      await expect.poll(async () => client.find(note)).toBeUndefined();
      await expect(browserStripTab(browser, note)).toHaveCount(0);
      await expect(notice).toHaveCount(0);
    }
  );
});

test("many closes and the last page that fail", async ({ appPage, runtime, walk }) => {
  const { browser, client, ids } = await openPages(
    appPage,
    runtime,
    "/cart",
    "/note",
    "/orders",
    "/stock"
  );
  const kept = ids.slice(2);
  const [orders = "", stock = ""] = kept;
  // The daemon closes the first two pages. The answer for the other two is a failure.
  await appPage.route(manyCloses, async route => {
    const body = route.request().postDataJSON() as { tabs: { tab_id: string }[] };
    const accepted = body.tabs.filter(tab => !kept.includes(tab.tab_id));
    const response = await route.fetch({ postData: { ...body, tabs: accepted } });
    const result = (await response.json()) as { closed: string[]; failed: unknown[] | null };
    const failed = kept.map(tab_id => ({
      tab_id,
      code: "browser_failed",
      message: "The daemon could not save the close.",
    }));
    await route.fulfill({
      response,
      json: { ...result, failed: [...(result.failed ?? []), ...failed] },
    });
  });
  await openStart(browser);
  await browser.getByRole("button", { name: "Close all", exact: true }).click();
  await walk.observe(
    "22",
    "Only the two pages that failed return, with one message that gives the count",
    appPage,
    async () => {
      await expect(appPage.getByText("2 tabs could not close.", { exact: true })).toHaveCount(1);
      await expect.poll(() => stripOrder(browser)).toEqual(kept);
      expect((await client.list()).map(tab => tab.tab_id).sort()).toEqual([...kept].sort());
      await expect(closeToast(appPage)).toHaveCount(0);
    }
  );
  await appPage.unroute(manyCloses);

  // Another client closes the page after this client selects ×, and before the daemon answers.
  const pattern = new RegExp(`/browsers/${orders}(?:\\?.*)?$`);
  await appPage.route(pattern, async route => {
    if (route.request().method() !== "DELETE") return route.fallback();
    await client.close(orders);
    await route.continue();
  });
  await selectPage(browser, stock);
  // The message of the two failures stays until the operator dismisses it.
  await browser.getByRole("button", { name: "Dismiss notice" }).click();
  await expect(closeNotice(browser)).toHaveCount(0);
  await closeWithButton(browser, orders);
  await walk.observe(
    "24",
    "The close of a page that another client closed first gives no error",
    appPage,
    async () => {
      await expect.poll(async () => client.find(orders)).toBeUndefined();
      expect(await stripOrder(browser)).toEqual([stock]);
      await expect(closeNotice(browser)).toHaveCount(0);
      await expect(closeToast(appPage)).toHaveCount(0);
    }
  );

  const refusal = await refuseCloses(appPage, stock);
  await stripTab(browser, stock).click();
  await appPage.keyboard.press(closeKeys);
  const toast = closeToast(appPage);
  await walk.observe(
    "23",
    "The window of the last page closes, and a toast says that the page could not close",
    appPage,
    async () => {
      await expect(browser).toHaveCount(0);
      await expect(toast).toHaveCount(1);
      await expect(toast).toContainText("1 tab could not close.");
      await expect(toast.getByRole("button", { name: "Retry" })).toBeVisible();
      expect(await client.find(stock)).toBeDefined();
    }
  );
  await refusal.stop();
  await toast.getByRole("button", { name: "Retry" }).click();
  await walk.observe("23 · Retry", "Retry in the toast closes the page", appPage, async () => {
    await expect.poll(async () => client.list()).toEqual([]);
    await expect(browser).toHaveCount(0);
  });
});

test("what a reopen returns", async ({ appPage, runtime, walk }) => {
  const { agent: shop, browser, client } = await openAgentSession(appPage, runtime);
  const own = await client.open(site.url("/note"), { session_id: shop.sessionId });
  const cart = await shop.open(site.url("/cart"));
  const orders = await shop.open(site.url("/orders"));
  const stock = await shop.open(site.url("/stock"));
  for (const act of [
    { action: "set_appearance", zoom: 1.5 },
    { action: "resize", viewport: { mode: "freeform", width: 800, height: 600 } },
  ]) {
    toolOutput(await shop.call("act", { tab_id: orders, ...act }));
  }
  toolOutput(await shop.call("control", { tab_id: orders, action: "release" }));
  await shop.window.getByRole("button", { name: /^Browser, 4 tabs/ }).click();
  await selectPage(browser, own);
  await typeInPage(browser, client, { tabId: own, color: purple, text: "lamp" });
  await expect(browserStripTab(browser, own)).toContainText("Note lamp");
  const facts = async (tabId: string) => {
    const tab = await client.find(tabId);
    return (
      tab && {
        id: tab.tab_id,
        url: tab.url,
        zoom: tab.zoom,
        // A page that fills the window gets its size from the bars above it.
        viewport: tab.viewport.mode === "fill" ? "fill" : tab.viewport,
        group: tab.group,
        position: tab.position,
      }
    );
  };
  const before = [await facts(own), await facts(orders)];
  const order = await stripOrder(browser);
  const color = await groupColor(browser, "Review the shop");

  await appPage.keyboard.press(closeKeys);
  await expect(browserStripTab(browser, own)).toHaveCount(0);
  await closeWithButton(browser, orders);
  await expect(browserStripTab(browser, orders)).toHaveCount(0);
  await expect.poll(async () => (await client.list()).length).toBe(2);
  await stripTab(browser, cart).click();
  await appPage.keyboard.press(reopenKeys);
  await walk.observe(
    "27 · newest first",
    "The newest page returns first, with its id, address, zoom, viewport, group and position",
    appPage,
    async () => {
      await expect(stripTab(browser, orders)).toHaveAttribute("aria-selected", "true");
      await expect(browserStripTab(browser, own)).toHaveCount(0);
      expect(await facts(orders)).toEqual(before[1]);
      expect(await groupColor(browser, "Review the shop")).toBe(color);
    }
  );
  await appPage.keyboard.press(reopenKeys);
  await walk.observe(
    "27–28",
    "The operator's page returns to the first place, and its form text does not return",
    appPage,
    async () => {
      await expect(stripTab(browser, own)).toHaveAttribute("aria-selected", "true");
      expect(await stripOrder(browser)).toEqual(order);
      await expect(browserStripTab(browser, own)).not.toContainText("lamp");
      await browserPageOnScreen(browser, purple);
      expect(await facts(own)).toEqual(before[0]);
    }
  );

  await appPage.keyboard.press(closeKeys);
  await expect(browserStripTab(browser, own)).toHaveCount(0);
  await appPage.keyboard.press(reopenKeys);
  await expect(stripTab(browser, own)).toHaveAttribute("aria-selected", "true");
  const reopened = await client.find(own);
  // The scenario gives this interval. A close that arrives late must not end the new page.
  await appPage.waitForTimeout(10_000);
  await walk.observe(
    "30",
    "A page that returned at once is still open after 10 seconds",
    appPage,
    async () => {
      await browserPageOnScreen(browser, purple);
      expect(await client.find(own)).toMatchObject({ life: reopened?.life, state: "ready" });
      await expectQuiet(appPage);
    }
  );

  await closeWithButton(browser, stock);
  await expect(browserStripTab(browser, stock)).toHaveCount(0);
  const secret = await client.open(site.url("/secret"), {
    session_id: shop.sessionId,
    browser_profile: "incognito",
    ephemeral: true,
  });
  await selectPage(browser, secret);
  await appPage.keyboard.press(closeKeys);
  await expect(browserStripTab(browser, secret)).toHaveCount(0);
  await appPage.keyboard.press(reopenKeys);
  await walk.observe(
    "31",
    "After a private page closes, the shortcut returns the last persistent page",
    appPage,
    async () => {
      await expect(stripTab(browser, stock)).toHaveAttribute("aria-selected", "true");
      await expect(browserStripTab(browser, secret)).toHaveCount(0);
      expect((await client.list({ closed: "true" })).map(tab => tab.tab_id)).not.toContain(secret);
      await expectPicture(browser);
    }
  );
});

test("the shortcut with nothing to return", async ({ appPage, runtime, walk }) => {
  const client = browserClient(runtime, await openProject(appPage, runtime));
  const browser = await openAppWindow(appPage, "Browser", "browser");
  await expect(addressField(browser)).toBeEditable();
  const answer = appPage.waitForResponse(/\/browser-reopen(?:\?.*)?$/);
  await appPage.keyboard.press(reopenKeys);
  await walk.observe(
    "32",
    "Nothing changes in a Browser that closed no page",
    appPage,
    async () => {
      await answer;
      await expect(browser).toHaveCount(1);
      await expect(stripTabs(browser)).toHaveCount(0);
      expect(await client.list()).toEqual([]);
      await expect(closeToast(appPage)).toHaveCount(0);
    }
  );
});

test("the tab strip with the pointer", async ({ appPage, runtime, walk }) => {
  const { browser, client, ids } = await openPages(
    appPage,
    runtime,
    "/cart",
    "/orders",
    "/stock",
    "/note"
  );
  const [cart = "", orders = "", stock = "", note = ""] = ids;
  await closeWithButton(browser, orders);
  await walk.observe(
    "35",
    "× on a page that is not active keeps the page on screen",
    appPage,
    async () => {
      expect(await stripOrder(browser)).toEqual([cart, stock, note]);
      await expect(stripTab(browser, cart)).toHaveAttribute("aria-selected", "true");
      await browserPageOnScreen(browser, blue);
    }
  );
  await stripTab(browser, stock).click({ button: "middle" });
  await walk.observe("36", "The middle button closes only its page", appPage, async () => {
    await expect(stripTabs(browser)).toHaveCount(2);
    expect(await stripOrder(browser)).toEqual([cart, note]);
    await expect(stripTab(browser, cart)).toHaveAttribute("aria-selected", "true");
  });

  await stripTab(browser, note).click({ button: "right" });
  await appPage.getByRole("menuitem", { name: "Pin", exact: true }).click();
  await expect(browserStripTab(browser, note)).toHaveAttribute("data-pinned", "");
  await stripTab(browser, note).click({ button: "middle" });
  await walk.observe(
    "37",
    "The middle button does not close a pinned page, which goes first",
    appPage,
    async () => {
      expect(await stripOrder(browser)).toEqual([note, cart]);
      expect(await client.find(note)).toMatchObject({ pinned: true });
    }
  );
  await stripTab(browser, note).click({ button: "right" });
  await appPage.getByRole("menuitem", { name: /^Close(?! others)/ }).click();
  await walk.observe("37 · menu", "Close in its menu closes the pinned page", appPage, async () => {
    await expect(browserStripTab(browser, note)).toHaveCount(0);
    await expect.poll(async () => client.find(note)).toBeUndefined();
  });
});

test("two groups, a partial failure and a read-only view", async ({ appPage, runtime, walk }) => {
  const { agent: shop, browser, client } = await openAgentSession(appPage, runtime);
  const reviewers = [
    await shop.delegate(checkout, "Checkout reviewer"),
    await shop.delegate(contrast, "Contrast reviewer"),
  ] as const;
  const pages: string[][] = [];
  for (const reviewer of reviewers) {
    pages.push([await reviewer.open(site.url("/cart")), await reviewer.open(site.url("/orders"))]);
  }
  const [first = [], second = []] = pages;
  await shop.window.getByRole("button", { name: /^Browser, 4 tabs/ }).click();
  await expect(stripGroups(browser)).toHaveCount(2);
  const name = (label: string, tabs: string) =>
    browser.getByRole("button", { name: new RegExp(`^${label}, ${tabs}`) });
  await name("Checkout reviewer", "2 tabs").click();
  await appPage.reload({ waitUntil: "domcontentloaded" });
  const folded = name("Checkout reviewer", "2 tabs");
  await walk.observe(
    "38",
    "A collapsed group shows its name and its count, and stays collapsed after a reload",
    appPage,
    async () => {
      await expect(folded).toHaveAttribute("aria-expanded", "false");
      await expect(name("Contrast reviewer", "2 tabs")).toHaveAttribute("aria-expanded", "true");
      await expect.poll(() => stripOrder(browser)).toEqual(second);
    }
  );
  const color = await groupColor(browser, "Checkout reviewer");

  // The daemon closes the first page of the group. The answer for the second one is a failure.
  await appPage.route(manyCloses, async route => {
    const body = route.request().postDataJSON() as { tabs: { tab_id: string }[] };
    const accepted = body.tabs.filter(tab => tab.tab_id !== first[1]);
    const response = await route.fetch({ postData: { ...body, tabs: accepted } });
    const result = (await response.json()) as object;
    const failed = [
      { tab_id: first[1], code: "browser_failed", message: "The daemon could not save the close." },
    ];
    await route.fulfill({ response, json: { ...result, failed } });
  });
  await folded.click({ button: "right" });
  await appPage.getByRole("menuitem", { name: "Close group" }).click();
  await walk.observe(
    "41",
    "Only the page that failed returns to its group, with one message below the address",
    appPage,
    async () => {
      await expect(closeNotice(browser)).toHaveText("orders could not close.");
      await expect(name("Checkout reviewer", "1 tab")).toBeVisible();
      await expect(name("Contrast reviewer", "2 tabs")).toBeVisible();
      expect(await groupColor(browser, "Checkout reviewer")).toBe(color);
    }
  );
  await appPage.unroute(manyCloses);
  await browser.getByRole("button", { name: "Try again" }).click();
  await walk.observe(
    "39 and 41 · another try",
    "The group closes, and the pages of the other subagent stay",
    appPage,
    async () => {
      await expect(stripGroups(browser)).toHaveCount(1);
      await expect
        .poll(async () => (await client.list()).map(tab => tab.tab_id).sort())
        .toEqual([...second].sort());
      await expect(closeNotice(browser)).toHaveCount(0);
    }
  );
  await stripTab(browser, second[0] ?? "").click();
  await appPage.keyboard.press(reopenKeys);
  await walk.observe(
    "40",
    "The last page of the group returns to its group, in the same color",
    appPage,
    async () => {
      await expect(name("Checkout reviewer", "1 tab")).toBeVisible();
      expect(await groupColor(browser, "Checkout reviewer")).toBe(color);
      await expectPicture(browser);
    }
  );

  // All profiles is the read-only view of a Browser.
  await runtime.requestJSON("/api/profiles", {
    method: "POST",
    body: JSON.stringify({ name: "marketing" }),
  });
  await appPage.reload({ waitUntil: "domcontentloaded" });
  const profiles = profilesOperatorSelectors(appPage);
  await profiles.switcher.click();
  await profiles.switcherAll.click();
  await expect(profiles.switcher).toHaveAccessibleName("Profile: All profiles");
  // The Browser stays open beside the session. The button of the session would close it.
  await expect(browser).toBeVisible();
  const requests = closeRequests(appPage);
  await stripTab(browser, second[0] ?? "").click();
  await walk.observe(
    "43",
    "A read-only view has no × on a page, and Close group is disabled",
    appPage,
    async () => {
      await browserStripTab(browser, second[0] ?? "").hover();
      await expect(browser.getByRole("button", { name: "Close tab" })).toHaveCount(0);
      await name("Contrast reviewer", "2 tabs").click({ button: "right" });
      await expect(appPage.getByRole("menuitem", { name: "Close group" })).toBeDisabled();
    }
  );
  await appPage.keyboard.press("Escape");
  await stripTab(browser, second[0] ?? "").click();
  await appPage.keyboard.press(closeKeys);
  await walk.observe(
    "13",
    "In a read-only view, the shortcut sends no close request for a page. It closes the window",
    appPage,
    async () => {
      await expect(browser).toHaveCount(0);
      expect(requests).toEqual([]);
      expect(await client.list()).toHaveLength(3);
    }
  );
  // All profiles does not read the count of the pages, so the button has only its name.
  await shop.window.getByRole("button", { name: "Browser", exact: true }).click();
  await walk.observe(
    "13 · pages",
    "The window opens again with the three pages, and no close request went out",
    appPage,
    async () => {
      await expect(name("Checkout reviewer", "1 tab")).toBeVisible();
      await expect(name("Contrast reviewer", "2 tabs")).toBeVisible();
      expect(requests).toEqual([]);
    }
  );
});

test("the archive of a session", async ({ appPage, runtime, walk }) => {
  const { agent: shop, browser, client } = await openAgentSession(appPage, runtime);
  const cart = await shop.open(site.url("/cart"));
  await shop.window.getByRole("button", { name: /^Browser, 1 tab/ }).click();
  await expect(stripTab(browser, cart)).toHaveAttribute("aria-selected", "true");
  const closedByAgent = await shop.open(site.url("/orders"));
  await selectPage(browser, closedByAgent);
  toolOutput(await shop.call("close", { tab_id: closedByAgent }));
  await walk.observe(
    "14 · agent",
    "The agent closes the visible page, and the window shows the next page",
    appPage,
    async () => {
      await expect(browserStripTab(browser, closedByAgent)).toHaveCount(0);
      await expect(stripTab(browser, cart)).toHaveAttribute("aria-selected", "true");
      await browserPageOnScreen(browser, blue);
      await expectQuiet(appPage);
    }
  );
  await appPage.goto(runtime.url(`/browser/${closedByAgent}`), { waitUntil: "domcontentloaded" });
  await walk.observe(
    "15 · agent",
    "A link to that page says that an agent closed it",
    appPage,
    async () => {
      await expect(
        appWindow(appPage, "browser").getByRole("heading", { name: "An agent closed this tab" })
      ).toBeVisible();
    }
  );
  await appPage.goto(runtime.url(`/agents/${shopper}/sessions/${shop.sessionId}`), {
    waitUntil: "domcontentloaded",
  });
  // The Browser beside the session still shows the closed page of the link.
  await selectPage(browser, cart);

  await shop.close();
  agent = undefined;
  await client.session(shop.sessionId, "/prompt/cancel");
  await client.session(shop.sessionId, "/archive?stop=true");
  await walk.observe(
    "16",
    "The archive of the session closes the window of its Browser",
    appPage,
    async () => {
      await expect(browser).toHaveCount(0);
      expect(await client.list()).toEqual([]);
    }
  );
});
