import { spawn, type ChildProcess } from "node:child_process";
import { once } from "node:events";

import type { Browser, Locator, Page, Request } from "@playwright/test";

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
  windowID,
} from "../fixtures/os-navigation";
import { addSecondWorkspace, openPeerPage } from "../fixtures/os-shell-helpers";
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
import { osShellSelectors } from "../fixtures/selectors";
import { completeOnboardingIfPrompted } from "../fixtures/workspace";

import {
  addressField,
  browserClient,
  expectPicture,
  launchPaths,
  noteField,
  openProject,
  openStart,
  restartDaemon,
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
  browserWindowOn,
  openPreviousJournal,
  pinWindow,
  showPreviousPage,
  startPreviousAgent,
  startPreviousRelease,
  stopPreviousRelease,
  waitForSavedActiveWindow,
} from "./previous-release";
import { expect, test } from "./walk";

// Web E2E-011 upgrades a layout that a seeder wrote. Here a build of v0.8.14 saves the layout.
// Desktop E2E proves the two header controls at 566 px and the pages of the desktop runtime.
const blue = "#1d4ed8";
const green = "#15803d";
const purple = "#7e22ce";
const shopper = "restore-shopper";

let site: BrowserTestSite;
let agent: BrowserAgent | undefined;

test.use({
  // Without a limit, one action that cannot occur uses all the time of its test.
  actionTimeout: 60_000,
  runtimeOptions: browserAgentRuntimeOptions(shopper),
});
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
/** The Start and Journal windows of a layout, with the project that limits each one. */
const staticPins = (snapshot: WindowManagerSnapshot) =>
  Object.fromEntries(
    browserWindows(snapshot)
      .filter(({ route }) => ["/browser", "/browser/journal"].includes(route.pathname))
      .map(({ route }) => [route.pathname, route.search.workspace ?? "no pin"])
  );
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
  const desktop = (await windowManagerSnapshot(runtime, workspaceId)).windows[cartWindow];
  if (!desktop) throw new Error("v0.8.14 has no window for the cart page.");
  const journalWindow = await openPreviousJournal(runtime, workspaceId, desktop.desktop_id);
  await pinWindow(runtime, workspaceId, pinnedWindow, true);
  await splitWindowBeside(runtime, workspaceId, splitWindow, shop.windowId, "right");
  await show(cart);
  await waitForSavedActiveWindow(runtime, workspaceId, cartWindow);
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
      await expectPicture(windowOn(page, notesWindow));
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
      await expectPicture(browser);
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
  // With a Browser in focus, the command returns a page of that Browser and not the window.
  await showTab(page, runtime, workspaceId, journalWindow);
  await runCommand(page, "reopen closed tab", "window.tab.reopen");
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
  // No click opened these windows after the restart, so no window published its own title.
  const osTab = osShellSelectors(page).tabOfWindow;
  await walk.observe(
    "12 · names",
    "The OS tab of a session Browser has the name of its session before the first click on it",
    page,
    async () => {
      await expect(osTab(pinnedWindow)).toHaveAttribute("aria-selected", "false");
      await expect(osTab(pinnedWindow)).toContainText("Browser · Review the shop");
      await expect(osTab(notesWindow)).toContainText("Browser");
      await expect(osTab(notesWindow)).not.toContainText("Review the shop");
    }
  );
  await showTab(page, runtime, workspaceId, pinnedWindow);
  await walk.observe(
    "12 · name after the click",
    "The name stays the same when the window opens",
    page,
    async () => {
      await expectPicture(windowOn(page, pinnedWindow));
      await expect(osTab(pinnedWindow)).toContainText("Browser · Review the shop");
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
  await waitForSavedActiveWindow(runtime, workspaceId, cartWindow);
  const saved = (await windowManagerSnapshot(runtime, workspaceId)).windows[cartWindow];
  if (!saved) throw new Error("v0.8.14 has no window for the cart page.");
  const journalWindow = await openPreviousJournal(runtime, workspaceId, saved.desktop_id);
  await waitForSavedActiveWindow(runtime, workspaceId, journalWindow);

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
    const browser = windowOn(page, kept[0]?.id ?? "");
    await expect(browser).toBeVisible();
    // A trial click waits for the end of the desktop animation.
    await stripTabs(browser).first().click({ trial: true });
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
  // Recent lists only addresses that no open page shows.
  await client.close(await client.open(site.url("/receipt")));
  // The dock shows the last page, so the recent addresses are on Start.
  const browser = await openAppWindow(appPage, "Browser", "browser");
  await openStart(browser);
  await walk.observe(
    "Display 1",
    "Browser from the dock has the workspace pages, and its Start has the recent addresses",
    appPage,
    async () => {
      expect([...(await stripOrder(browser))].sort()).toEqual([theme, long].sort());
      const recent = browser.locator('[data-slot="list-group"]').filter({ hasText: "Recent" });
      await expect(recent.getByRole("button", { name: "receipt" })).toBeVisible();
      await expect(recent.getByRole("button", { name: "theme" })).toHaveCount(0);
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

  await walk.observe(
    "Display 5 · picture",
    "The page shows its dark colors again",
    appPage,
    async () => {
      const canvas = browser.getByLabel("Browser page", { exact: true });
      await expect
        .poll(() =>
          canvas.evaluate(element => {
            if (!(element instanceof HTMLCanvasElement)) return "";
            const context = element.getContext("2d");
            const [red = 0, greenPart = 0, bluePart = 0] =
              context?.getImageData(4, element.height - 4, 1, 1).data ?? [];
            return greenPart > red && greenPart > bluePart ? "dark" : "light";
          })
        )
        .toBe("dark");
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
  await walk.observe(
    "Display 7–8 · title",
    "The strip gives the new page its name within five seconds",
    appPage,
    async () => {
      await expect(stripTab(browser, cart)).toContainText("orders", { timeout: 5_000 });
    }
  );
});

test("one page in two windows", async ({ appPage, browser: chromium, runtime, walk }) => {
  site.serve("/note", browserRowPage(purple, noteField));
  const client = browserClient(runtime, await openProject(appPage, runtime));
  const note = await client.open(site.url("/note"));
  const first = await showPage(appPage, runtime, note);
  await typeInPage(first, client, { tabId: note, color: purple, text: "lamp" });
  await expect(browserStripTab(first, note)).toContainText("Note lamp");
  const owner = async () => (await client.find(note))?.control.owner ?? "";
  const typed = Date.now();

  const peer = await openPeerPage(chromium, runtime);
  const tickets: string[] = [];
  const count = (request: Request) => {
    if (request.url().includes("/attach-ticket")) tickets.push(request.url());
  };
  const resizes = { first: 0, second: 0 };
  const countResizes = (client: keyof typeof resizes) => (request: Request) => {
    if (request.method() !== "POST" || !new URL(request.url()).pathname.endsWith("/act")) return;
    if (request.postDataJSON()?.action === "resize") resizes[client] += 1;
  };
  /** The resize actions of both clients in 10 seconds. */
  const resizesInTenSeconds = async () => {
    Object.assign(resizes, { first: 0, second: 0 });
    await appPage.waitForTimeout(10_000);
    return { ...resizes };
  };
  appPage.on("request", countResizes("first"));
  peer.on("request", countResizes("second"));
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

    await appPage.waitForTimeout(3_000);
    await walk.observe(
      "Display 21 · size",
      "Two windows of different sizes send no size while the page stays in one of them",
      appPage,
      async () => {
        expect(await resizesInTenSeconds()).toEqual({ first: 0, second: 0 });
        // Only a client that has control sends a size, so without control the count proves nothing.
        expect(await owner()).toMatch(/^human/);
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
    resizes.second = 0;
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
    await peer.waitForTimeout(3_000);
    await walk.observe(
      "Display 23 · size",
      "Show here sends the size of the second window one time at most, and then no client sends one",
      peer,
      async () => {
        expect(resizes.second).toBeLessThanOrEqual(1);
        expect(await resizesInTenSeconds()).toEqual({ first: 0, second: 0 });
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

test("upgrade the pins of all projects", async ({ browser: chromium, runtime, walk }) => {
  // v0.8.13 limited Start and Journal of All projects to one project. v0.8.14 cannot save that.
  const page = await previousPage(chromium);
  const first = await startPreviousRelease(page, runtime, "v0.8.13");
  const second = await addSecondWorkspace(runtime, first.id);
  await browserClient(runtime, first.id).open(site.url("/cart"));
  await browserClient(runtime, second.id).open(site.url("/stock"));
  await setGlobalScope(page, true);
  const layout = () => windowManagerSnapshot(runtime, "global");
  const dockStart = await windowID(await openAppWindow(page, "Browser", "browser"));
  await windowOn(page, dockStart).getByRole("button", { name: "Journal", exact: true }).click();
  await expect
    .poll(async () => staticPins(await layout()))
    .toMatchObject({
      "/browser/journal": first.id,
    });
  const journal = browserWindowOn(await layout(), "journal") ?? "";
  // Start of the dock has no pin. Start that Journal opens has one.
  await executeWindowManagerCommand(runtime, "global", {
    commandId: "window.close",
    payload: { window_id: dockStart },
  });
  await expect(windowOn(page, dockStart)).toHaveCount(0);
  await windowOn(page, journal).getByRole("button", { name: "Browser", exact: true }).click();
  await expect
    .poll(async () => staticPins(await layout()))
    .toEqual({ "/browser": first.id, "/browser/journal": first.id });

  await page.goto("about:blank");
  await stopPreviousRelease(runtime, "v0.8.13");
  await restartDaemon(page, runtime);
  await openShell(page, runtime);
  await setGlobalScope(page, true);
  await walk.observe(
    "Profiles 2",
    "After the upgrade, Start and Journal of All projects have no project pin",
    page,
    async () => {
      expect(staticPins(await layout())).toEqual({
        "/browser": "no pin",
        "/browser/journal": "no pin",
      });
    }
  );
  const start = Object.values((await layout()).windows).find(
    ({ route }) => route.pathname === "/browser"
  );
  if (!start) throw new Error("The upgrade kept no Start window.");
  await showTab(page, runtime, "global", start.id);
  await walk.observe(
    "Profiles 2 · Start",
    "The saved Start window lists the pages of both projects",
    page,
    async () => {
      for (const title of ["cart", "stock"]) {
        await expect(startRow(windowOn(page, start.id), title)).toBeVisible();
      }
    }
  );
  await page.context().close();
});

/** A server that the agent of a session left behind. The daemon finds it by the session marker. */
async function startDevServer(sessionId: string): Promise<{ child: ChildProcess; port: string }> {
  const child = spawn(
    process.execPath,
    [
      "-e",
      `require("node:http").createServer((_, response) => response.end("shop"))
        .listen(0, "127.0.0.1", function () { process.stdout.write(String(this.address().port)); });`,
    ],
    {
      detached: true,
      stdio: ["ignore", "pipe", "ignore"],
      env: { ...process.env, COMPOZY_SESSION_ID: sessionId },
    }
  );
  const [output] = await once(child.stdout, "data");
  return { child, port: String(output).trim() };
}

test("two projects and user", async ({ appPage, runtime, walk }) => {
  const firstId = await openProject(appPage, runtime);
  const second = await addSecondWorkspace(runtime, firstId);
  const first = await runtime.resolveWorkspace(launchPaths(runtime).workspaceDir);
  const owners = [
    { id: firstId, name: first.name, title: "cart" },
    { id: second.id, name: second.name, title: "stock" },
    { id: "@user", name: "User", title: "notes" },
  ];
  const pages = new Map<string, string>();
  const servers = new Map<string, Awaited<ReturnType<typeof startDevServer>>>();
  const owned = (row: Locator, name: string) => row.getByText(name, { exact: true });
  try {
    for (const { id, title } of owners) {
      pages.set(id, await browserClient(runtime, id).open(site.url(`/${title}`)));
      const { session } = await runtime.requestJSON<{ session: { id: string } }>("/api/sessions", {
        method: "POST",
        body: JSON.stringify({ agent_name: shopper, workspace: id, name: `Serve ${title}` }),
      });
      servers.set(id, await startDevServer(session.id));
    }
    // Start reads the servers once, so the daemon must know them before Start opens.
    await expect
      .poll(
        async () =>
          (
            await runtime.requestJSON<{ servers: unknown[] }>(
              "/api/browser-servers?all_workspaces=true"
            )
          ).servers.length,
        { timeout: 45_000 }
      )
      .toBe(owners.length);

    await openShell(appPage, runtime);
    await setGlobalScope(appPage, true);
    const start = await windowID(await openAppWindow(appPage, "Browser", "browser"));
    const startWindow = windowOn(appPage, start);
    const badges = async () => {
      for (const { name, title } of owners) {
        await expect(owned(startRow(startWindow, title), name)).toBeVisible();
      }
    };
    await walk.observe(
      "Profiles 4 · badges",
      "Start in All projects gives each page the badge of its project or User",
      appPage,
      badges
    );
    const list = startWindow.locator('[data-slot="list-group"]').filter({ hasText: "Dev servers" });
    await list.scrollIntoViewIfNeeded();
    await walk.observe(
      "Profiles 4 · dev servers",
      "Each dev server has the badge of the project or User that runs it",
      appPage,
      async () => {
        const rows = list.locator('[data-slot="listing-row"]');
        await expect(rows).toHaveCount(owners.length);
        for (const { id, name } of owners) {
          const row = rows.filter({ hasText: `:${servers.get(id)?.port}` });
          await expect(owned(row, name)).toBeVisible();
        }
      }
    );
    await startWindow.getByRole("button", { name: "Journal", exact: true }).click();
    const journal = appWindow(appPage, "browser");
    await walk.observe(
      "Profiles 4 · Journal",
      "Journal in All projects gives each entry the badge of its project or User",
      appPage,
      async () => {
        await expect(journal).toHaveAttribute("data-instance-key", "global:journal");
        for (const { name, title } of owners) {
          const entries = journal
            .locator('[data-slot="timeline-event-body"]')
            .filter({ hasText: title });
          await expect(owned(entries.first(), name)).toBeVisible();
        }
      }
    );

    const windows = new Map<string, string>();
    for (const { id, name, title } of owners) {
      await showTab(appPage, runtime, "global", start);
      await startRow(startWindow, title).getByRole("button", { name: title }).first().click();
      await walk.observe(
        `Profiles 3 · ${title}`,
        `The page opens in the Browser of its owner, ${name}, and its route names that owner`,
        appPage,
        async () => {
          const browser = appWindow(appPage, "browser");
          await expect(browser).toHaveAttribute("data-instance-key", id);
          await expect(addressField(browser)).toHaveValue(site.url(`/${title}`));
          const { windows: saved } = await windowManagerSnapshot(runtime, "global");
          const route = Object.values(saved).find(window => window.instance_key === id)?.route;
          expect(route).toMatchObject({
            pathname: `/browser/${pages.get(id)}`,
            search: { workspace: id },
          });
          await expectPicture(browser);
        }
      );
      windows.set(id, await windowID(appWindow(appPage, "browser")));
    }
    for (const windowId of windows.values()) {
      const browser = windowOn(appPage, windowId);
      await showTab(appPage, runtime, "global", windowId);
      await browser.getByRole("button", { name: "Close window" }).click();
      await expect(browser).toHaveCount(0);
    }
    await showTab(appPage, runtime, "global", start);
    await walk.observe(
      "Profiles 3 · closed windows",
      "With each window closed, Start still lists each page under its owner",
      appPage,
      async () => {
        await badges();
        for (const { id } of owners) {
          const tabs = await browserClient(runtime, id).list();
          expect(tabs.map(({ tab_id }) => tab_id)).toEqual([pages.get(id)]);
        }
      }
    );
  } finally {
    for (const { child } of servers.values()) child.kill("SIGKILL");
  }
});
