import type { Browser, Page, Request } from "@playwright/test";

import {
  browserAgentRuntimeOptions,
  browserPageOnScreen,
  browserRowPage,
  browserStripTab,
  clickBrowserRow,
  startBrowserTestSite,
  type BrowserAgent,
  type BrowserTestSite,
} from "../fixtures/browser-agent";
import {
  appWindow,
  commandPalette,
  openAppWindow,
  openCommandPalette,
  paletteRow,
  setGlobalScope,
} from "../fixtures/os-navigation";
import { openPeerPage } from "../fixtures/os-shell-helpers";
import {
  executeWindowManagerCommand,
  nodeWindowIds,
  showTab,
  splitWindowBeside,
  tabForWindow,
  windowManagerSnapshot,
  type WindowManagerSnapshot,
} from "../fixtures/os-shell-wm";
import type { BrowserRuntime } from "../fixtures/runtime";
import { completeOnboardingIfPrompted } from "../fixtures/workspace";

import {
  addressField,
  browserClient,
  noteField,
  openProject,
  restartDaemon,
  selectPage,
  setBrowserSettings,
  showPage,
  startRow,
  stripGroups,
  stripOrder,
  stripTab,
  stripTabs,
} from "./browser-steps";
import {
  browserWindowOn,
  pinWindow,
  showPreviousPage,
  startPreviousAgent,
  startPreviousRelease,
  stopPreviousRelease,
} from "./previous-release";
import { expect, test } from "./walk";

// Web E2E-011 upgrades a layout that a seeder wrote. Here the published v0.8.14 saves the layout.
// Desktop E2E proves the two header controls at 566 px and the pages of the desktop runtime.
const blue = "#1d4ed8";
const green = "#15803d";
const purple = "#7e22ce";
const shopper = "restore-shopper";

let site: BrowserTestSite;
let agent: BrowserAgent | undefined;

test.use({ runtimeOptions: browserAgentRuntimeOptions(shopper) });
test.beforeEach(async () => {
  agent = undefined;
  site = await startBrowserTestSite();
});
test.afterEach(async () => {
  await agent?.close();
  await site.close();
});

/** A page of the previous release, in a browser that never opened this branch. */
async function previousPage(chromium: Browser): Promise<Page> {
  return (await chromium.newContext({ viewport: { width: 1440, height: 900 } })).newPage();
}

async function startShop(page: Page, runtime: BrowserRuntime) {
  const workspaceId = (await startPreviousRelease(page, runtime)).id;
  const shop = await startPreviousAgent(page, runtime, workspaceId, shopper);
  agent = shop;
  return { client: browserClient(runtime, workspaceId), shop, workspaceId };
}

/** Ends the turn, stops v0.8.14 and starts this branch on the same home. */
async function upgrade(
  page: Page,
  runtime: BrowserRuntime,
  workspaceId: string,
  shop: BrowserAgent
): Promise<WindowManagerSnapshot> {
  await shop.close();
  agent = undefined;
  await browserClient(runtime, workspaceId).session(shop.sessionId, "/prompt/cancel");
  const saved = await windowManagerSnapshot(runtime, workspaceId);
  await page.goto("about:blank");
  await stopPreviousRelease(runtime);
  await restartDaemon(page, runtime);
  return saved;
}

async function openShell(page: Page, runtime: BrowserRuntime) {
  await page.goto(runtime.url("/"), { waitUntil: "domcontentloaded" });
  await completeOnboardingIfPrompted(page);
}

async function runCommand(page: Page, query: string, commandId: string) {
  const palette = await openCommandPalette(page);
  await palette.getByPlaceholder("Search apps, sessions, and actions…").fill(query);
  await paletteRow(palette, commandId).click();
  await expect(commandPalette(page)).toHaveCount(0);
}

const windowOn = (page: Page, windowId: string) => page.getByTestId(`os-window-${windowId}`);
const browserWindows = (snapshot: WindowManagerSnapshot) =>
  Object.values(snapshot.windows).filter(({ app }) => app === "browser");
const windowOrder = (snapshot: WindowManagerSnapshot) =>
  snapshot.desktops.map(desktop => desktop.tabs.map(tab => nodeWindowIds(tab.root)));

test("upgrade a layout with an active window", async ({ browser: chromium, runtime, walk }) => {
  const page = await previousPage(chromium);
  const { client, shop, workspaceId } = await startShop(page, runtime);
  const cart = await shop.open(site.url("/cart"));
  const receipt = await shop.open(site.url("/receipt"));
  const orders = await shop.open(site.url("/orders"));
  const stock = await shop.open(site.url("/stock"));
  const notes = await client.open(site.url("/notes"));
  const show = (route: string) => showPreviousPage(page, runtime, workspaceId, route);
  const cartWindow = await show(cart);
  const receiptWindow = await show(receipt);
  const pinnedWindow = await show(orders);
  const splitWindow = await show(stock);
  const notesWindow = await show(notes);
  const journalWindow = await show("journal");
  await pinWindow(runtime, workspaceId, pinnedWindow, true);
  await splitWindowBeside(runtime, workspaceId, splitWindow, shop.windowId, "right");
  await show(cart);
  const addresses = Object.fromEntries((await client.list()).map(tab => [tab.tab_id, tab.url]));

  const saved = await upgrade(page, runtime, workspaceId, shop);
  await openShell(page, runtime);
  const sessionKey = `${workspaceId}:session:${shop.sessionId}`;
  const snapshot = () => windowManagerSnapshot(runtime, workspaceId);
  const browser = windowOn(page, cartWindow);
  const sessionPages = [cart, receipt, orders, stock];
  await walk.observe(
    "1–3 and 5",
    "The active window stays, the second ordinary window goes, and the pinned window, the split and Journal keep their places",
    page,
    async () => {
      const upgraded = await snapshot();
      expect(windowOrder(upgraded)).toEqual(
        windowOrder(saved).map(tabs => tabs.filter(ids => !ids.includes(receiptWindow)))
      );
      expect(tabForWindow(upgraded, pinnedWindow)?.pinned).toBe(true);
      const conversation = tabForWindow(upgraded, shop.windowId);
      expect(conversation && nodeWindowIds(conversation.root)).toEqual([
        shop.windowId,
        splitWindow,
      ]);
      expect(upgraded.windows[journalWindow]?.route.pathname).toBe("/browser/journal");
      expect(upgraded.windows[cartWindow]?.instance_key).toBe(sessionKey);
      await expect(browser).toBeVisible();
      await expect(stripTab(browser, cart)).toHaveAttribute("aria-selected", "true");
    }
  );
  await walk.observe(
    "4 and 8",
    "The strip shows the four session pages in the group of their creator, with the saved addresses",
    browser,
    async () => {
      await expect(stripGroups(browser)).toHaveCount(1);
      await expect(stripTabs(browser)).toHaveCount(4);
      expect([...(await stripOrder(browser))].sort()).toEqual([...sessionPages].sort());
      const urls = Object.fromEntries((await client.list()).map(tab => [tab.tab_id, tab.url]));
      expect(urls).toEqual(addresses);
    }
  );
  await runCommand(page, "back", "window.nav.back");
  await walk.observe(
    "4 · Back",
    "Back shows the page of the ordinary window that merged",
    page,
    async () => {
      await expect(stripTab(browser, receipt)).toHaveAttribute("aria-selected", "true");
      await expect(addressField(browser)).toHaveValue(site.url("/receipt"));
    }
  );

  await showTab(page, runtime, workspaceId, notesWindow);
  await walk.observe(
    "8 · workspace",
    "The workspace Browser has only the operator's page",
    page,
    async () => {
      await expect.poll(() => stripOrder(windowOn(page, notesWindow))).toEqual([notes]);
    }
  );

  await showTab(page, runtime, workspaceId, cartWindow);
  await setBrowserSettings(runtime, { idle_tab_timeout: "10s" });
  const hidden = [cart, orders, notes];
  const states = async (ids: readonly string[]) =>
    (await client.list()).filter(tab => ids.includes(tab.tab_id)).map(tab => tab.state);
  await expect.poll(() => states(hidden), { timeout: 45_000 }).toEqual(hidden.map(() => "dormant"));
  await browser.getByRole("button", { name: "All tabs", exact: true }).click();
  const all = page.getByRole("dialog", { name: "All tabs" });
  await walk.observe("9", "The hidden pages stay in the list as Asleep", page, async () => {
    for (const title of ["cart", "orders"]) {
      await expect(
        all.getByRole("button", { name: new RegExp(`^${title}.*Asleep`) })
      ).toBeVisible();
    }
    expect((await client.list()).length).toBe(5);
  });
  await page.keyboard.press("Escape");

  const facts = async () => ({
    pages: (await client.list())
      .map(tab => [tab.tab_id, tab.group.key, tab.group.color])
      .sort(([a], [b]) => String(a).localeCompare(String(b))),
    windows: windowOrder(await snapshot()),
  });
  const before = await facts();
  await restartDaemon(page, runtime);
  await openShell(page, runtime);
  await walk.observe(
    "10",
    "A second restart gives the same ids, groups and windows",
    page,
    async () => {
      expect(await facts()).toEqual(before);
      await expect(stripTabs(browser)).toHaveCount(4);
    }
  );
  await selectPage(browser, orders);
  await walk.observe(
    "10 · return",
    "A page that slept returns with its address",
    page,
    async () => {
      await expect(addressField(browser)).toHaveValue(site.url("/orders"));
      await expect.poll(() => states([orders])).toEqual(["ready"]);
    }
  );
  await setBrowserSettings(runtime, { idle_tab_timeout: "30m" });

  const keys = [`${workspaceId}:journal`, sessionKey, workspaceId];
  await runCommand(page, "undo layout", "layout.undo");
  await walk.observe(
    "11 · Undo",
    "Undo on the saved history removes the split, and each Browser keeps its session or workspace",
    page,
    async () => {
      await expect
        .poll(async () => {
          const tab = tabForWindow(await snapshot(), shop.windowId);
          return tab && nodeWindowIds(tab.root);
        })
        .toEqual([shop.windowId]);
      const undone = await snapshot();
      expect(browserWindowOn(undone, stock)).toBeDefined();
      for (const window of browserWindows(undone)) expect(keys).toContain(window.instance_key);
    }
  );
  await showTab(page, runtime, workspaceId, notesWindow);
  await windowOn(page, notesWindow).getByRole("button", { name: "Close window" }).click();
  await expect(windowOn(page, notesWindow)).toHaveCount(0);
  await runCommand(page, "reopen window", "window.reopen");
  await walk.observe(
    "11 · Reopen window",
    "The window of the workspace Browser returns with its page",
    page,
    async () => {
      const browserOfWorkspace = appWindow(page, "browser");
      await expect(browserOfWorkspace).toHaveAttribute("data-instance-key", workspaceId);
      await expect.poll(() => stripOrder(browserOfWorkspace)).toEqual([notes]);
    }
  );

  await pinWindow(runtime, workspaceId, pinnedWindow, false);
  await restartDaemon(page, runtime);
  await openShell(page, runtime);
  await walk.observe(
    "12",
    "With no pin and no split, both windows stay after a restart",
    page,
    async () => {
      const restarted = await snapshot();
      expect(tabForWindow(restarted, pinnedWindow)?.pinned).toBe(false);
      expect(restarted.windows[pinnedWindow]?.instance_key).toBe(sessionKey);
      const split = browserWindowOn(restarted, stock);
      expect(split && restarted.windows[split]?.instance_key).toBe(sessionKey);
      expect(split && tabForWindow(restarted, split)?.root.kind).toBe("leaf");
    }
  );
  await page.context().close();
});

test("upgrade a layout with two desktops", async ({ browser: chromium, runtime, walk }) => {
  const page = await previousPage(chromium);
  const { client, shop, workspaceId } = await startShop(page, runtime);
  const [cart = "", receipt = "", refund = "", help = ""] = [
    await shop.open(site.url("/cart")),
    await shop.open(site.url("/receipt")),
    await shop.open(site.url("/refund")),
    await shop.open(site.url("/help")),
  ];
  const second = "desktop-second";
  await executeWindowManagerCommand(runtime, workspaceId, {
    commandId: "desktop.create",
    payload: { desktop_id: second, name: "Second" },
  });
  for (const tabId of [refund, help]) {
    await executeWindowManagerCommand(runtime, workspaceId, {
      commandId: "window.open",
      payload: {
        window: {
          id: `walk-${tabId}`,
          app: "browser",
          instance_key: tabId,
          route: { pathname: `/browser/${tabId}`, search: {} },
          desktop_id: second,
        },
      },
    });
  }
  const show = (route: string) => showPreviousPage(page, runtime, workspaceId, route);
  const cartWindow = await show(cart);
  const receiptWindow = await show(receipt);
  // The older page is the one that the operator used last.
  await show(cart);
  await runtime.requestJSON(`/api/workspaces/${workspaceId}/browsers/${cart}/navigate`, {
    method: "POST",
    body: JSON.stringify({ url: site.url("/cart") }),
  });
  await show("journal");

  await upgrade(page, runtime, workspaceId, shop);
  await openShell(page, runtime);
  await walk.observe(
    "6",
    "With no ordinary window active, the window of the page that was used last stays",
    page,
    async () => {
      const { windows } = await windowManagerSnapshot(runtime, workspaceId);
      expect(windows[cartWindow]?.route.pathname).toBe(`/browser/${cart}`);
      expect(windows[receiptWindow]).toBeUndefined();
    }
  );
  await showTab(page, runtime, workspaceId, cartWindow);
  await walk.observe("6 · strip", "Its strip has the four pages of the session", page, async () => {
    const browser = windowOn(page, cartWindow);
    await expect(stripTabs(browser)).toHaveCount(4);
    await expect(stripTab(browser, cart)).toHaveAttribute("aria-selected", "true");
    expect((await client.list()).length).toBe(4);
  });
  await page
    .getByRole("navigation", { name: "Desktops" })
    .getByRole("button", { name: /Second/ })
    .click();
  await walk.observe("7", "The second desktop keeps its own Browser window", page, async () => {
    const upgraded = await windowManagerSnapshot(runtime, workspaceId);
    const kept = browserWindows(upgraded).filter(({ desktop_id }) => desktop_id === second);
    expect(kept.map(({ instance_key }) => instance_key)).toEqual([
      `${workspaceId}:session:${shop.sessionId}`,
    ]);
    await expect(windowOn(page, kept[0]?.id ?? "")).toBeVisible();
  });
  await page.context().close();
});

test("a page and its display settings", async ({ appPage, runtime, walk }) => {
  const title = "averylongtitleofapagethatdoesnotfitinatabofthestrip";
  site.serve(
    "/theme",
    `${browserRowPage(blue)}<style>@media (prefers-color-scheme: dark){body{background:${green}}}</style>`
  );
  const workspaceId = await openProject(appPage, runtime);
  const client = browserClient(runtime, workspaceId);
  const theme = await client.open(site.url("/theme"));
  const long = await client.open(site.url(`/${title}`));
  const browser = await openAppWindow(appPage, "Browser", "browser");
  await walk.observe(
    "Display 1",
    "Browser from the dock shows the workspace pages and the recent addresses",
    appPage,
    async () => {
      expect([...(await stripOrder(browser))].sort()).toEqual([theme, long].sort());
      const recent = browser.locator('[data-slot="list-group"]').filter({ hasText: "Recent" });
      await expect(recent.getByRole("button", { name: "theme" })).toBeVisible();
    }
  );

  for (const act of [
    { action: "set_appearance", color_scheme: "dark", zoom: 1.5 },
    { action: "resize", viewport: { mode: "freeform", width: 800, height: 600 } },
  ]) {
    await runtime.requestJSON(`/api/workspaces/${workspaceId}/browsers/${theme}/act`, {
      method: "POST",
      body: JSON.stringify(act),
    });
  }
  await showPage(appPage, runtime, theme);
  const display = async () => {
    const tab = await client.find(theme);
    return [tab?.url, tab?.zoom, tab?.color_scheme, tab?.viewport];
  };
  const before = await display();
  await restartDaemon(appPage, runtime);
  await showPage(appPage, runtime, theme);
  await walk.observe(
    "Display 3 and 5",
    "After a restart, the page has its address, zoom, dark appearance and viewport",
    appPage,
    async () => {
      expect(before).toEqual([
        site.url("/theme"),
        1.5,
        "dark",
        expect.objectContaining({ mode: "freeform", width: 800, height: 600 }),
      ]);
      expect(await display()).toEqual(before);
    }
  );

  await stripTab(browser, long).hover();
  await walk.observe("Display 9", "The tooltip gives the full title", appPage, async () => {
    await expect(appPage.getByRole("tooltip").or(tooltip(appPage)).first()).toContainText(title);
  });
  await walk.observe("Display 10", "The address row is below the tab strip", appPage, async () => {
    const strip = await browserStripTab(browser, theme).boundingBox();
    const address = await addressField(browser).boundingBox();
    expect(strip && address && strip.y + strip.height <= address.y).toBe(true);
  });
});

const tooltip = (page: Page) => page.locator('[data-slot="tooltip-content"]');

test("all projects", async ({ appPage, runtime, walk }) => {
  site.serve("/cart", browserRowPage(blue, `<a href="/orders">Orders</a>`));
  site.serve("/orders", browserRowPage(green));
  const client = browserClient(runtime, await openProject(appPage, runtime));
  const cart = await client.open(site.url("/cart"));
  await setGlobalScope(appPage, true);
  const start = await openAppWindow(appPage, "Browser", "browser");
  await walk.observe(
    "Profiles 1",
    "Start in All projects lists the project page, and its address names no workspace",
    appPage,
    async () => {
      await expect(startRow(start, "cart")).toBeVisible();
      const url = new URL(appPage.url());
      expect(url.pathname).toBe("/browser");
      expect(url.searchParams.has("workspace")).toBe(false);
    }
  );
  await startRow(start, "cart").getByRole("button", { name: /cart/ }).first().click();
  const browser = appWindow(appPage, "browser");
  await browserPageOnScreen(browser, blue);
  const route = new URL(appPage.url());
  await restartDaemon(appPage, runtime);
  await appPage.goto(route.href, { waitUntil: "domcontentloaded" });
  await completeOnboardingIfPrompted(appPage);
  await clickBrowserRow(await browserPageOnScreen(browser, blue), 0);
  await walk.observe(
    "Display 7–8",
    "After a restart, the project page that All projects opened still responds",
    appPage,
    async () => {
      await browserPageOnScreen(browser, green);
      expect((await client.find(cart))?.url).toBe(site.url("/orders"));
    }
  );
});

test("one page in two windows", async ({ appPage, browser: chromium, runtime, walk }) => {
  site.serve("/note", browserRowPage(purple, noteField));
  const client = browserClient(runtime, await openProject(appPage, runtime));
  const note = await client.open(site.url("/note"));
  const first = await showPage(appPage, runtime, note);
  await clickBrowserRow(await browserPageOnScreen(first, purple), 0);
  await appPage.keyboard.type("lamp");
  await expect(browserStripTab(first, note)).toContainText("Note lamp");
  const owner = async () => (await client.find(note))?.control.owner ?? "";
  const typed = Date.now();

  const peer = await openPeerPage(chromium, runtime);
  const tickets: string[] = [];
  const count = (request: Request) => {
    if (request.url().includes("/attach-ticket")) tickets.push(request.url());
  };
  try {
    const second = await showPage(peer, runtime, note);
    const away = (window: typeof first) => window.locator('[data-state="elsewhere"]');
    await walk.observe(
      "Display 20–21",
      "The second window says that the page is in another window, and offers Show here",
      peer,
      async () => {
        await expect(away(second)).toContainText("This page is in another window");
        await expect(away(second).getByRole("button", { name: "Show here" })).toBeEnabled();
        await expect(away(first)).toHaveCount(0);
      }
    );
    for (const page of [peer, appPage]) {
      await page.bringToFront();
      await stripTab(page === peer ? second : first, note).click();
    }
    await walk.observe(
      "Display 21 · focus",
      "A change of focus between the windows does not move the page",
      appPage,
      async () => {
        await browserPageOnScreen(first, purple);
        await expect(away(second)).toBeVisible();
      }
    );

    appPage.on("request", count);
    peer.on("request", count);
    await expect.poll(owner, { timeout: 60_000 }).not.toMatch(/^human/);
    const seconds = Math.round((Date.now() - typed) / 1000);
    await walk.observe(
      "Display 22",
      `Control ended after ${seconds} seconds, with no reconnection and no new ticket`,
      appPage,
      async () => {
        expect(seconds).toBeGreaterThanOrEqual(28);
        expect(tickets).toEqual([]);
        await browserPageOnScreen(first, purple);
        await expect(first.getByText(/^Reconnecting/)).toHaveCount(0);
      }
    );
    await clickBrowserRow(await browserPageOnScreen(first, purple), 0);
    await appPage.keyboard.press("End");
    await appPage.keyboard.type(" shade");
    await walk.observe(
      "Display 22 · input",
      "The first window takes control again and the page accepts text",
      appPage,
      async () => {
        await expect(browserStripTab(first, note)).toContainText("Note lamp shade");
        expect(await owner()).toMatch(/^human/);
      }
    );

    await peer.setViewportSize({ width: 1000, height: 640 });
    await away(second).getByRole("button", { name: "Show here" }).click();
    await walk.observe(
      "Display 23",
      "Show here moves the page to the second window. It fits that window and keeps its text",
      peer,
      async () => {
        await browserPageOnScreen(second, purple);
        await expect(browserStripTab(second, note)).toContainText("Note lamp shade");
        expect(await owner()).toMatch(/^human/);
      }
    );
    await appPage.bringToFront();
    await stripTab(first, note).click();
    await walk.observe(
      "Display 24",
      "The first window has the same message, and its focus does not move the page",
      appPage,
      async () => {
        await expect(away(first)).toContainText("This page is in another window");
        await browserPageOnScreen(second, purple);
      }
    );
    await away(first).getByRole("button", { name: "Show here" }).click();
    await walk.observe(
      "Display 25",
      "The page returns to the first window with its text, so it did not load again",
      appPage,
      async () => {
        await browserPageOnScreen(first, purple);
        await expect(browserStripTab(first, note)).toContainText("Note lamp shade");
        await expect(away(second)).toBeVisible();
      }
    );
  } finally {
    await peer.context().close();
  }
});
