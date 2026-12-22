import type { Locator, Page } from "@playwright/test";

import {
  browserRowPage,
  browserStripTab,
  clickBrowserRow,
  startBrowserTestSite,
  toolOutput,
  type BrowserTestSite,
} from "../fixtures/browser-agent";
import { sessionWindow, windowID } from "../fixtures/os-navigation";
import { showTab } from "../fixtures/os-shell-wm";
import type { BrowserRuntime } from "../fixtures/runtime";
import { settingsOperatorSelectors } from "../fixtures/selectors";

import {
  browserClient,
  expectConnected,
  openProject,
  selectPage,
  showPage,
  stripTabs,
} from "./browser-steps";
import {
  browserSubagentRuntimeOptions,
  startDelegatingAgent,
  type DelegatingAgent,
} from "./browser-subagent";
import { expectPortuguese, pt } from "./portuguese-steps";
import { expect, test, type Walk } from "./walk";

// The other walks prove the behavior in English. This walk reads the same screens in Portuguese.
// The change of runtime and the profile of the agents are not here: they need the desktop app.
const shopper = "portuguese-shopper";
const auditor = "portuguese-auditor";
const checkout = "portuguese-checkout";
const blue = "#1d4ed8";
const green = "#15803d";
const purple = "#7e22ce";
const screens = [
  { width: 1440, height: 900 },
  { width: 390, height: 844 },
];

let site: BrowserTestSite;
let agents: DelegatingAgent[] = [];

test.use({
  // One control that is not there must not use the time of the other surfaces.
  actionTimeout: 15_000,
  runtimeOptions: browserSubagentRuntimeOptions({
    parents: [shopper, auditor],
    workers: [checkout],
  }),
});
test.beforeEach(async () => {
  agents = [];
  site = await startBrowserTestSite();
});
test.afterEach(async () => {
  await Promise.all(agents.map(agent => agent.close()));
  await site.close();
});

const b = (key: string, values?: Record<string, string | number>) =>
  pt(`browser/browser_${key}`, values);
const connection = new RegExp(`^(?:${b("connecting")}|${b("reconnecting")})$`);
const button = (scope: Page | Locator, name: string) =>
  scope.getByRole("button", { name, exact: true });

async function startAgent(
  page: Page,
  runtime: BrowserRuntime,
  workspaceId: string,
  agentName: string,
  name: string
) {
  const agent = await startDelegatingAgent(page, runtime, workspaceId, agentName, name);
  agents.push(agent);
  return agent;
}

/** One surface in Portuguese. A surface that does not open fails alone, and the walk continues. */
async function surface(
  walk: Walk,
  page: Page,
  step: string,
  expected: string,
  open: () => Promise<void>
) {
  await walk.observe(step, `${expected}. No text is in English or cut`, page, async () => {
    await open();
    await expectPortuguese(page);
  });
  // A menu, a list or a dialog of this surface must not cover the next one.
  const layer = page.getByRole("menu").or(page.getByRole("dialog")).or(page.getByRole("tooltip"));
  for (let press = 0; press < 3 && (await layer.count()) > 0; press += 1) {
    await page.keyboard.press("Escape");
    await layer
      .first()
      .waitFor({ state: "hidden", timeout: 1_000 })
      .catch(() => undefined);
  }
}

/** The page has the size of its area and takes input. The shared step finds it by its English name. */
async function operatorPage(browser: Locator) {
  const canvas = browser.getByLabel(b("browser_page"), { exact: true });
  await expect
    .poll(() =>
      canvas.evaluate(element => {
        const page = element.getBoundingClientRect();
        const area = element.parentElement?.getBoundingClientRect();
        return (
          element.tabIndex === 0 &&
          area !== undefined &&
          Math.abs(area.width - page.width) <= 2 &&
          Math.abs(area.height - page.height) <= 2
        );
      })
    )
    .toBe(true);
  return canvas;
}

/** The last row of the page is on screen in its color, also while an agent has control. */
const showsColor = (browser: Locator, color: string) =>
  browser.getByLabel(b("browser_page"), { exact: true }).evaluate((element, hex) => {
    if (!(element instanceof HTMLCanvasElement) || element.height < 8) return false;
    const pixel = element.getContext("2d")?.getImageData(4, element.height - 4, 1, 1).data;
    return [1, 3, 5].every(
      (at, part) => Math.abs(Number.parseInt(hex.slice(at, at + 2), 16) - (pixel?.[part] ?? 0)) < 12
    );
  }, color);

/** Waits up to 10 seconds, so a failure gives the real time. The limit is 3 seconds. */
async function expectInThreeSeconds(ready: () => Promise<boolean>) {
  const started = Date.now();
  await expect.poll(ready, { timeout: 10_000, intervals: [50] }).toBe(true);
  expect(Date.now() - started).toBeLessThan(3_000);
}

/** The language button of the rail, or of the bar at the bottom of a narrow screen. */
async function choosePortuguese(page: Page) {
  await page.locator('[data-slot="os-rail-language"]:visible').click();
  await page.getByRole("option", { name: "Português (Brasil)", exact: true }).click();
  await expect(page.locator("html")).toHaveAttribute("lang", "pt-BR");
}

/** The tabs, the selected tab and the color of the group of each tab, without any text. */
const stripState = (browser: Locator) =>
  stripTabs(browser).evaluateAll(tabs =>
    tabs.map(tab => ({
      id: tab.getAttribute("data-tab-id"),
      selected: tab.querySelector('[role="tab"]')?.getAttribute("aria-selected"),
      group:
        tab
          .closest<HTMLElement>('[data-slot="tab-strip-group"]')
          ?.style.getPropertyValue("--tab-group") ?? "",
    }))
  );

const groupName = (browser: Locator, name: string, count: string) =>
  browser.getByRole("button", { name: new RegExp(`^${name}, ${count}(?:,|$)`) });

async function showSession(page: Page, runtime: BrowserRuntime, agent: string, id: string) {
  await page.goto(runtime.url(`/agents/${agent}/sessions/${id}`), {
    waitUntil: "domcontentloaded",
  });
  const window = sessionWindow(page, id);
  await expect(window.getByText("browser agent ready")).toBeVisible();
  return window;
}

const browserIcon = (window: Locator) =>
  window.getByRole("button", {
    name: new RegExp(`^${pt("session_work/session_work_browser_name")}(?:,|$)`),
  });

for (const screen of screens) {
  const size = `${screen.width} px`;

  test(`tabs and menus at ${size}`, async ({ appPage, runtime, walk }) => {
    const workspaceId = await openProject(appPage, runtime);
    const client = browserClient(runtime, workspaceId);
    const other = await startAgent(appPage, runtime, workspaceId, auditor, "Check the prices");
    await other.open(site.url("/prices"));
    const parent = await startAgent(appPage, runtime, workspaceId, shopper, "Review the shop");
    const worker = await parent.delegate(checkout, "Checkout reviewer");
    await parent.open(site.url("/cart"));
    const payment = await worker.open(site.url("/payment"));
    await worker.open(site.url("/orders"));
    const session = { session_id: parent.sessionId };
    const ledger = await client.open(site.url("/ledger"), session);
    const stock = await client.open(site.url("/stock"), session);
    const closed = await client.open(site.url("/returns"), session);
    await appPage.setViewportSize(screen);
    const browser = await showPage(appPage, runtime, payment);
    await expect(stripTabs(browser)).toHaveCount(6);
    await client.close(closed);
    await expect(stripTabs(browser)).toHaveCount(5);
    const before = await stripState(browser);
    const browserWindow = await windowID(browser);
    await appPage.evaluate(() => {
      document.documentElement.dataset.walkLoad = "first";
    });
    const expectSameStrip = async () => {
      await expect(appPage.locator("html")).toHaveAttribute("lang", "pt-BR");
      await expect(appPage.locator("html")).toHaveAttribute("data-walk-load", "first");
      await expect.poll(() => stripState(browser)).toEqual(before);
      await expect(groupName(browser, "Checkout reviewer", "2 abas")).toBeVisible();
      await expect(browser.getByRole("button", { name: /, 1 aba(?:,|$)/ })).toBeVisible();
    };

    if (screen.width > 1000) {
      const settings = appPage.locator('[data-slot="os-window-surface"][data-app="settings"]');
      await appPage.locator('[data-slot="os-rail-settings"]:visible').click();
      await settingsOperatorSelectors(settings).shell.sectionLink("appearance").click();
      await settings.getByTestId("os-appearance-language").click();
      await surface(walk, appPage, "language", "Settings changes to Portuguese", async () => {
        await appPage.getByRole("option", { name: "Português (Brasil)", exact: true }).click();
        await expect(appPage.locator("html")).toHaveAttribute("lang", "pt-BR");
      });
      if (!(await browser.isVisible())) await showTab(appPage, runtime, workspaceId, browserWindow);
    } else {
      await choosePortuguese(appPage);
    }
    await surface(
      walk,
      appPage,
      "strip",
      "The tabs, the groups and the selected page stay, and each group has its count",
      expectSameStrip
    );

    await surface(walk, appPage, "group menu", "The menu of a group is open", async () => {
      await groupName(browser, "Checkout reviewer", "2 abas").click({ button: "right" });
      await expect(
        appPage.getByRole("menuitem", { name: b("close_group"), exact: true })
      ).toBeVisible();
    });
    await surface(walk, appPage, "tab menu of an agent", "The menu of a tab is open", async () => {
      await browserStripTab(browser, payment).click({ button: "right" });
      await expect(appPage.getByRole("menuitem", { name: b("close_group") })).toBeVisible();
    });
    await surface(walk, appPage, "tab menu of the operator", "The menu can pin", async () => {
      await selectPage(browser, ledger);
      await browserStripTab(browser, ledger).click({ button: "right" });
      await expect(appPage.getByRole("menuitem", { name: b("pin"), exact: true })).toBeVisible();
    });
    await surface(walk, appPage, "more menu", "The menu of the page is open", async () => {
      await button(browser, b("more")).click();
      await expect(
        appPage.getByRole("menuitem", { name: b("clear_cookies_and_cache_2") })
      ).toBeVisible();
    });
    await surface(
      walk,
      appPage,
      "page switcher",
      "The list has each group and the closed page",
      async () => {
        await button(browser, b("all_tabs")).click();
        const list = appPage.getByRole("dialog", { name: b("all_tabs") });
        await expect(list.getByRole("region", { name: b("your_tabs") })).toBeVisible();
        await expect(list.getByRole("region", { name: b("recently_closed") })).toBeVisible();
      }
    );
    await surface(walk, appPage, "page switcher · no result", "No tab matches", async () => {
      await button(browser, b("all_tabs")).click();
      const list = appPage.getByRole("dialog", { name: b("all_tabs") });
      await list.getByLabel(b("search_tabs")).fill("zzz");
      await expect(list.getByText(b("no_tab_matches_query", { query: "zzz" }))).toBeVisible();
    });
    await surface(walk, appPage, "collapsed group", "The tip has the count", async () => {
      const name = groupName(browser, "Checkout reviewer", "2 abas");
      await name.click();
      await expect(stripTabs(browser)).toHaveCount(3);
      await browserStripTab(browser, stock).hover();
      await name.hover();
      await expect(appPage.getByText(b("click_to_expand"))).toBeVisible();
    });
    await surface(walk, appPage, "start", "Start lists the open tabs", async () => {
      await button(browser, b("new_tab")).click();
      await expect(browser.getByText(b("count_open_tabs", { count: 5 }))).toBeVisible();
    });

    await surface(walk, appPage, "session icon", "The icon has 5 pages", async () => {
      const window = await showSession(appPage, runtime, shopper, parent.sessionId);
      await expect(browserIcon(window)).toHaveAccessibleName(/, 5 abas/);
      await browserIcon(window).hover();
      await expect(appPage.getByText("· 5 abas")).toBeVisible();
    });
    await surface(walk, appPage, "session icon · one page", "The icon has 1 page", async () => {
      const window = await showSession(appPage, runtime, auditor, other.sessionId);
      await expect(browserIcon(window)).toHaveAccessibleName(/, 1 aba(?:,|$)/);
    });
  });

  test(`control and requests at ${size}`, async ({ appPage, runtime, walk }) => {
    const alertPage = `<button id="confirm" onclick="alert('Confirm order')">Confirm</button>`;
    site.serve("/orders", browserRowPage(blue, `<p>Order 1</p>`));
    site.serve("/ledger", browserRowPage(green, alertPage));
    site.serve("/confirm", browserRowPage(purple, alertPage));
    const workspaceId = await openProject(appPage, runtime);
    const parent = await startAgent(appPage, runtime, workspaceId, shopper, "Review the shop");
    const orders = await parent.open(site.url("/orders"));
    const ledger = await browserClient(runtime, workspaceId).open(site.url("/ledger"), {
      session_id: parent.sessionId,
    });
    await appPage.setViewportSize(screen);
    await choosePortuguese(appPage);
    const browser = await showPage(appPage, runtime, orders);
    const take = button(browser, b("take_control"));

    toolOutput(await parent.call("control", { action: "take", tab_id: orders }));
    await surface(walk, appPage, "agent control", "The bar has Take control", async () => {
      await expect(take).toBeVisible();
      await expect(
        browser.getByRole("status").filter({ hasText: "usa esta página" })
      ).toBeVisible();
    });
    await surface(walk, appPage, "click on the page", "The message has Take control", async () => {
      await browser.locator('[data-slot="browser-control-layer"] > button').click();
      await expect(take).toHaveCount(2);
    });
    let waiting: ReturnType<DelegatingAgent["call"]> | undefined;
    await surface(walk, appPage, "operator control", "The bar names who waits", async () => {
      await take.first().click();
      await expect(button(browser, b("return_to_agent"))).toBeEnabled();
      waiting = parent.call("wait", {
        tab_id: orders,
        control_available: true,
        timeout_ms: 60_000,
      });
      waiting.catch(() => undefined);
      await expect(browser.getByText("está aguardando")).toBeVisible();
    });
    await surface(walk, appPage, "release", "The menu has Release control", async () => {
      await button(browser, b("more")).click();
      await expect(
        appPage.getByRole("menuitem", { name: b("release_control"), exact: true })
      ).toBeVisible();
    });
    await button(browser, b("return_to_agent")).click();
    await waiting;

    const login = parent.call("request_login", {
      tab_id: orders,
      reason: "Check the order status",
    });
    login.catch(() => undefined);
    await surface(walk, appPage, "sign-in in the Browser", "The bar has both answers", async () => {
      await expect(button(browser, b("done_signing_in"))).toBeVisible();
      await expect(button(browser, b("decline"))).toBeVisible();
    });
    await surface(walk, appPage, "sign-in in the session", "The card asks", async () => {
      const window = await showSession(appPage, runtime, shopper, parent.sessionId);
      const card = window.locator('[data-slot="session-sign-in-list"]');
      await expect(button(card, b("open_tab"))).toBeVisible();
      await expect(card.getByRole("time")).toBeVisible();
      await browserIcon(window).hover();
    });
    await surface(walk, appPage, "sign-in in Needs you", "The list has the request", async () => {
      await appPage.locator('[data-slot="os-menubar-bell"]').click();
      await expect(appPage.getByTestId(`os-attention-session-${parent.sessionId}`)).toBeVisible();
    });
    await showPage(appPage, runtime, orders);
    await button(browser, b("decline")).click();
    toolOutput(await login);

    await surface(
      walk,
      appPage,
      "dialog of the operator",
      "The dialog has its answer",
      async () => {
        await selectPage(browser, ledger);
        await clickBrowserRow(await operatorPage(browser), 0);
        await expect(appPage.getByRole("dialog").getByText(/ diz$/)).toBeVisible();
      }
    );

    const confirm = await parent.open(site.url("/confirm"));
    toolOutput(await parent.call("control", { action: "take", tab_id: confirm }));
    const answer = await parent.call("act", {
      tab_id: confirm,
      action: "click",
      selector: "#confirm",
    });
    // An alert stops the pictures of its page. The operator must not read this as a lost connection.
    await walk.observe("open alert · page", "The page stays connected", appPage, async () => {
      expect(toolOutput(answer)).toMatchObject({ dialog_pending: true });
      await selectPage(browser, confirm);
      await expectConnected(browser, connection, 12_000);
    });
    await surface(walk, appPage, "waiting dialog", "The tab asks for the answer", async () => {
      await expect(browserStripTab(browser, confirm).getByRole("tab")).toHaveAccessibleName(
        new RegExp(b("need_dialog"))
      );
      // A click closes the tooltip of the tab. It opens again only when the pointer comes back.
      await browser.getByRole("combobox", { name: b("address") }).hover();
      await browserStripTab(browser, confirm).hover();
      await expect(appPage.getByText(new RegExp(b("need_dialog"))).last()).toBeVisible();
    });
    await surface(walk, appPage, "waiting dialog in the session", "The icon asks", async () => {
      const window = await showSession(appPage, runtime, shopper, parent.sessionId);
      await expect(browserIcon(window)).toHaveAccessibleName(
        new RegExp(pt("session_work/session_work_browser_needs_dialog"))
      );
      await browserIcon(window).hover();
    });
    await showPage(appPage, runtime, confirm);
    const question = appPage.getByRole("dialog").getByText(/ diz$/);
    await walk.observe("open alert · answer", "Take control shows it in 3 s", appPage, async () => {
      await take.first().click();
      await expectInThreeSeconds(() => question.isVisible());
    });
    // `surface` closes the layers that it finds, and this alert must stay open for the next step.
    await walk.observe("answer the alert", "The dialog has its answer", appPage, async () => {
      await expect(question).toBeVisible();
      await expectPortuguese(appPage);
    });
    await walk.observe("after the answer", "The page shows in 3 s", appPage, async () => {
      await button(appPage.getByRole("dialog"), "OK").click();
      await expectInThreeSeconds(() => showsColor(browser, purple));
      await expect(browser.getByText(connection)).toHaveCount(0);
    });
  });

  test(`downloads and Settings at ${size}`, async ({ appPage, runtime, walk }) => {
    site.serve("/invoice.csv", { file: "item,total\nshirt,42\n" });
    site.serve("/report.csv", { file: "r".repeat(2048) });
    site.serve(
      "/exports",
      browserRowPage(
        green,
        `<a href="/invoice.csv">Invoice</a>`,
        `<a href="/report.csv">Report</a>`
      )
    );
    const workspaceId = await openProject(appPage, runtime);
    const parent = await startAgent(appPage, runtime, workspaceId, shopper, "Review the shop");
    const exports = await parent.open(site.url("/exports"));
    const client = browserClient(runtime, workspaceId);
    const orders = await parent.open(site.url("/orders"));
    const ledger = await client.open(site.url("/ledger"));
    await appPage.setViewportSize(screen);
    await choosePortuguese(appPage);
    const browser = await showPage(appPage, runtime, exports);
    for (const [index, name] of ["invoice.csv", "report.csv"].entries()) {
      toolOutput(
        await parent.call("act", {
          tab_id: exports,
          action: "click",
          selector: `a[href="/${name}"]`,
        })
      );
      await expect(button(browser, b("downloads_count", { count: index + 1 }))).toBeVisible();
    }
    await surface(walk, appPage, "downloads", "The list has two files", async () => {
      await button(browser, b("downloads_count", { count: 2 })).click();
      const list = appPage.getByRole("dialog", { name: b("downloads") });
      await expect(list.getByRole("listitem")).toHaveCount(2);
      await expect(list.getByText(b("not_saved_yet")).first()).toBeVisible();
      await expect(button(list, b("clear_list"))).toBeVisible();
    });

    await appPage.goto(runtime.url("/settings/browser"), { waitUntil: "domcontentloaded" });
    const settings = appPage.locator('[data-slot="os-window-surface"][data-app="settings"]');
    const headings = [
      { step: "settings · sleep and control", text: "sleep_and_control" },
      { step: "settings · new tabs", text: "new_tabs" },
      { step: "settings · profiles", text: "profiles_and_sign_ins" },
    ];
    for (const { step, text } of headings) {
      await surface(walk, appPage, step, "The section is on screen", async () => {
        const heading = settings
          .getByText(pt(`web_routes/web_routes_${text}`), { exact: true })
          .first();
        await expect(heading).toBeVisible();
        await heading.evaluate(element => element.scrollIntoView({ block: "start" }));
        await expect(heading).toBeInViewport();
      });
    }
    const clear = button(appPage, pt("web_routes/web_routes_clear_cookies_and_cache"));
    const dialog = appPage
      .getByRole("alertdialog")
      .or(appPage.getByRole("dialog"))
      .filter({ hasText: b("clear_browser_data") });
    const clearDefault = settings
      .locator('[data-slot="setting-row"]')
      .filter({ has: clear })
      .getByRole("button", { name: pt("web_routes/web_routes_clear_cookies_and_cache") });
    await surface(walk, appPage, "clear 3 abas", "It names 3 tabs", async () => {
      await clearDefault.click();
      await expect(dialog).toContainText("3 abas em Padrão");
    });
    await client.close(orders);
    await client.close(ledger);
    await surface(walk, appPage, "clear 1 aba", "It names 1 tab", async () => {
      await clearDefault.click();
      await expect(dialog).toContainText("1 aba em Padrão");
    });
  });
}
