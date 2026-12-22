import type { Locator, Page } from "@playwright/test";

import {
  browserAgentRuntimeOptions,
  browserPageOnScreen,
  browserRowPage,
  browserStripTab,
  clickBrowserRow,
  startBrowserTestSite,
  type BrowserTestSite,
} from "../fixtures/browser-agent";
import { appWindow, openAppWindow, setGlobalScope, windowID } from "../fixtures/os-navigation";
import { openPeerPage } from "../fixtures/os-shell-helpers";
import { showTab, windowManagerSnapshot } from "../fixtures/os-shell-wm";
import type { BrowserRuntime } from "../fixtures/runtime";
import { settingsOperatorSelectors } from "../fixtures/selectors";
import { completeOnboardingIfPrompted, ensureProjectWorkspace } from "../fixtures/workspace";
import { createDeferred } from "@/test/event-recorder";

import { expect, test } from "./walk";

// E2E-010 proves steps 2, 4 and 7 to 9. This walk has the other steps on a streamed page.
const blue = "#1d4ed8";
const green = "#15803d";
/** The client waits 2 s for the page. A command that is not on screen after that never comes. */
const reportWindow = 2_500;

let site: BrowserTestSite;

test.use({
  runtimeOptions: { ...browserAgentRuntimeOptions("browser-shopper"), newWindowPolicy: "tab" },
});
test.beforeEach(async () => {
  site = await startBrowserTestSite();
});
test.afterEach(() => site.close());

const activeTab = (browser: Locator) => browser.getByRole("tab", { selected: true });
const addressField = (browser: Locator) => browser.getByRole("combobox", { name: "Address" });
const commandPalette = (page: Page) => page.getByTestId("os-command-palette");
const pageKeyboard = (browser: Locator) => browser.getByLabel("Browser keyboard input");

/** A row with a text field. The operator sees a picture, so the tab title gives the value. */
const fieldRow = `<input style="display:block;box-sizing:border-box;width:100%;height:20vh;border:0;font:32px sans-serif;text-align:center"
  oninput="document.title = 'Field ' + (this.value || 'empty')">`;

/** On Linux, Control+1 also selects a desktop. A Mac client gives each chord one meaning. */
const reportMac = (page: Page) =>
  page.addInitScript(() => {
    Object.defineProperty(Navigator.prototype, "platform", { get: () => "MacIntel" });
  });

async function openPage(runtime: BrowserRuntime, workspaceId: string, pathname: string) {
  const { tab_id } = await runtime.requestJSON<{ tab_id: string }>(
    `/api/workspaces/${encodeURIComponent(workspaceId)}/browsers`,
    { method: "POST", body: JSON.stringify({ url: site.url(pathname) }) }
  );
  return tab_id;
}

async function openPages(page: Page, runtime: BrowserRuntime, ...pathnames: string[]) {
  await ensureProjectWorkspace(page, runtime);
  if (!runtime.paths) throw new Error("The walk requires a launch-mode runtime.");
  const { id: workspaceId } = await runtime.resolveWorkspace(runtime.paths.workspaceDir);
  const ids: string[] = [];
  for (const pathname of pathnames) ids.push(await openPage(runtime, workspaceId, pathname));
  return { ids, workspaceId };
}

async function showPage(page: Page, runtime: BrowserRuntime, tabId: string): Promise<Locator> {
  await page.goto(runtime.url(`/browser/${tabId}`), { waitUntil: "domcontentloaded" });
  await completeOnboardingIfPrompted(page);
  return appWindow(page, "browser");
}

async function selectPage(browser: Locator, tabId: string) {
  const tab = browserStripTab(browser, tabId).getByRole("tab");
  await tab.click();
  await expect(tab).toHaveAttribute("aria-selected", "true");
}

/** Clicks one row of the page, so that the page has the keyboard. The last row is empty. */
async function focusPage(browser: Locator, color: string, row = 4) {
  await clickBrowserRow(await browserPageOnScreen(browser, color), row);
  await expect(pageKeyboard(browser)).toBeFocused();
}

/** Marks this load of CompozyOS, and records if something canceled the last reload chord. */
async function watchReload(page: Page) {
  await page.evaluate(() => {
    document.documentElement.dataset.walkLoad = "first";
    window.addEventListener(
      "keydown",
      event => {
        if (event.code !== "KeyR") return;
        setTimeout(() => {
          document.documentElement.dataset.walkReload = event.defaultPrevented
            ? "canceled"
            : "allowed";
        });
      },
      { capture: true }
    );
  });
}

/** The test client has no reload shortcut of its own, so the canceled key is the real proof. */
async function expectNoReload(page: Page) {
  const root = page.locator("html");
  await expect(root).toHaveAttribute("data-walk-reload", "canceled");
  await expect(root).toHaveAttribute("data-walk-load", "first");
  await page.evaluate(() => delete document.documentElement.dataset.walkReload);
}

test("shortcuts of CompozyOS", async ({ appPage, runtime, walk }) => {
  await reportMac(appPage);
  site.serve("/field", browserRowPage(blue, fieldRow));
  site.serve("/orders", browserRowPage(green));
  const { ids, workspaceId } = await openPages(appPage, runtime, "/field", "/orders");
  const [field = "", orders = ""] = ids;
  const browser = await showPage(appPage, runtime, field);
  const tab = (id: string) => browserStripTab(browser, id).getByRole("tab");

  await walk.observe("1", "A text field of the page has the focus", appPage, async () => {
    await focusPage(browser, blue, 0);
    await appPage.keyboard.type("lamp");
    await expect(browserStripTab(browser, field)).toContainText("Field lamp");
  });

  await appPage.keyboard.press("Meta+t");
  await expect(addressField(browser)).toBeFocused();
  await appPage.keyboard.type("lamp shop");
  await walk.observe("3", "Command+T on Start keeps the focus and the text", appPage, async () => {
    await appPage.keyboard.press("Meta+t");
    await expect(addressField(browser)).toBeFocused();
    await expect(addressField(browser)).toHaveValue("lamp shop");
    await expect(activeTab(browser)).toHaveCount(0);
  });

  await selectPage(browser, field);
  await focusPage(browser, blue);
  await walk.observe("5", "Option+Command+Right shows the next page", appPage, async () => {
    await appPage.keyboard.press("Meta+Alt+ArrowRight");
    await expect(tab(orders)).toHaveAttribute("aria-selected", "true");
    await browserPageOnScreen(browser, green);
  });
  await focusPage(browser, green);
  await walk.observe("5", "Option+Command+Left shows the previous page", appPage, async () => {
    await appPage.keyboard.press("Meta+Alt+ArrowLeft");
    await expect(tab(field)).toHaveAttribute("aria-selected", "true");
    await browserPageOnScreen(browser, blue);
  });
  for (const [key, side, id, color] of [
    ["ArrowRight", "the first page", field, blue],
    ["ArrowLeft", "the last page", orders, green],
  ] as const) {
    await selectPage(browser, field);
    await focusPage(browser, blue);
    await appPage.keyboard.press("Meta+t");
    await expect(addressField(browser)).toBeFocused();
    await walk.observe("5", `Option+Command+${key} on Start shows ${side}`, appPage, async () => {
      await appPage.keyboard.press(`Meta+Alt+${key}`);
      await expect(tab(id)).toHaveAttribute("aria-selected", "true");
      await browserPageOnScreen(browser, color);
    });
  }

  const browserWindow = await windowID(browser);
  const loops = await openAppWindow(appPage, "Loops", "loops");
  await showTab(appPage, runtime, workspaceId, browserWindow);
  await focusPage(browser, green);
  for (const chord of ["Meta+Digit2", "Control+Tab"]) {
    await walk.observe(
      "6",
      `${chord} on a page selects the other desktop tab`,
      appPage,
      async () => {
        await appPage.keyboard.press(chord);
        await expect(loops).toBeVisible();
        await expect(browser).toHaveCount(0);
      }
    );
    await walk.observe("6", "Command+1 returns to the same page", appPage, async () => {
      await appPage.keyboard.press("Meta+Digit1");
      await expect(tab(orders)).toHaveAttribute("aria-selected", "true");
    });
    await focusPage(browser, green);
  }
});

test("all projects", async ({ appPage, runtime, walk }) => {
  await reportMac(appPage);
  site.serve("/project-page", browserRowPage(blue));
  site.serve("/user-page", browserRowPage(green));
  const { ids, workspaceId } = await openPages(appPage, runtime, "/project-page");
  const owners = new Map([
    [ids[0] ?? "", { key: workspaceId, name: "the project", color: blue }],
    [await openPage(runtime, "@user", "/user-page"), { key: "@user", name: "User", color: green }],
  ]);
  await appPage.goto(runtime.url("/"), { waitUntil: "domcontentloaded" });
  await completeOnboardingIfPrompted(appPage);
  await setGlobalScope(appPage, true);
  const browser = await openAppWindow(appPage, "Browser", "browser");
  const start = await windowID(browser);
  // The strip of Start gives the order of the pages.
  const strip = browser.locator('[data-slot="tab-strip-tab"]');
  await walk.observe("5", "Browser in All projects opens Start", appPage, async () => {
    await expect(browser).toHaveAttribute("data-instance-key", "global");
    await expect(strip).toHaveCount(owners.size);
    await expect(activeTab(browser)).toHaveCount(0);
    await expect(addressField(browser)).toBeVisible();
  });
  const order = await strip.evaluateAll(tabs => tabs.map(tab => tab.getAttribute("data-tab-id")));
  for (const [key, side, id] of [
    ["ArrowRight", "first", order.at(0)],
    ["ArrowLeft", "last", order.at(-1)],
  ] as const) {
    const owner = owners.get(id ?? "");
    if (!id || !owner) throw new Error(`The strip has an unknown page: ${id}`);
    await showTab(appPage, runtime, "global", start);
    await walk.observe(
      "5",
      `Option+Command+${key} on Start opens the ${side} page in the Browser of ${owner.name}`,
      appPage,
      async () => {
        await appPage.keyboard.press(`Meta+Alt+${key}`);
        await expect(browser).toHaveAttribute("data-instance-key", owner.key);
        await expect(browserStripTab(browser, id).getByRole("tab")).toHaveAttribute(
          "aria-selected",
          "true"
        );
        await expect(browser.getByText("Select the project or User")).toHaveCount(0);
        await browserPageOnScreen(browser, owner.color);
      }
    );
  }
});

test("page first", async ({ appPage, browser: client, runtime, walk }) => {
  // This page goes to another address and does not cancel the key.
  site.serve(
    "/leaving",
    browserRowPage(
      blue,
      `<script>addEventListener("keydown", e => { if (e.code === "KeyK") location.href = "/arrived"; })</script>`
    )
  );
  site.serve("/arrived", browserRowPage(green));
  const { ids } = await openPages(appPage, runtime, "/leaving", "/arrived");
  const [leaving = "", shared = ""] = ids;
  const browser = await showPage(appPage, runtime, leaving);
  await focusPage(browser, blue);
  await walk.observe("10", "No command runs on the page that follows", appPage, async () => {
    await appPage.keyboard.press("ControlOrMeta+k");
    await expect(browserStripTab(browser, leaving)).toContainText("arrived");
    await appPage.waitForTimeout(reportWindow);
    await expect(commandPalette(appPage)).toHaveCount(0);
  });

  await selectPage(browser, shared);
  await browserPageOnScreen(browser, green);
  const secondPage = await openPeerPage(client, runtime);
  try {
    const secondBrowser = await showPage(secondPage, runtime, shared);
    // One operator has a page in one window at a time. The other window shows this message.
    const away = secondBrowser.locator('[data-state="elsewhere"]');
    await expect(away).toContainText("This page is in another window");
    await focusPage(browser, green);
    await appPage.keyboard.press("ControlOrMeta+k");
    await walk.observe("11", "The palette opens in the client with the key", appPage, () =>
      expect(commandPalette(appPage)).toBeVisible()
    );
    await walk.observe("11", "The second client shows no palette", secondPage, async () => {
      await secondPage.waitForTimeout(reportWindow);
      await expect(commandPalette(secondPage)).toHaveCount(0);
      await expect(activeTab(secondBrowser)).toHaveAccessibleName(/^arrived/);
      await expect(away).toBeVisible();
    });
  } finally {
    await secondPage.context().close();
  }
});

test("editing keys", async ({ appPage, runtime, walk }) => {
  await appPage.context().grantPermissions(["clipboard-read", "clipboard-write"], {
    origin: new URL(runtime.url("/")).origin,
  });
  site.serve("/field", browserRowPage(blue, fieldRow));
  site.serve(
    "/notes",
    browserRowPage(
      green,
      `<div contenteditable style="height:20vh;background:#fff;font:32px/2 sans-serif;text-align:center"
        oninput="document.title = (this.querySelector('b, strong') ? 'Bold ' : 'Plain ') + this.textContent">meeting</div>`
    )
  );
  const { ids, workspaceId } = await openPages(appPage, runtime, "/field", "/notes");
  const [field = "", notes = ""] = ids;
  const browser = await showPage(appPage, runtime, field);
  const sidebar = () =>
    appPage.evaluate(() => window.localStorage.getItem("compozy:session:sidebar:v1"));
  const shell = async () => {
    const { windows } = await windowManagerSnapshot(runtime, workspaceId);
    return { windows: Object.keys(windows).sort(), sidebar: await sidebar() };
  };
  const before = await shell();
  const expectShell = async () => {
    await expect(commandPalette(appPage)).toHaveCount(0);
    expect(await shell()).toEqual(before);
  };

  await focusPage(browser, blue, 0);
  await appPage.keyboard.type("blue lamp");
  await expect(browserStripTab(browser, field)).toContainText("Field blue lamp");
  await walk.observe("12", "Select all and copy give the text of the field", appPage, async () => {
    await appPage.keyboard.press("ControlOrMeta+a");
    await appPage.keyboard.press("ControlOrMeta+c");
    await expect
      .poll(() => appPage.evaluate(() => navigator.clipboard.readText()))
      .toBe("blue lamp");
    await expectShell();
  });
  for (const [key, name, value] of [
    ["x", "Cut empties the field", "Field empty"],
    ["v", "Paste returns the text", "Field blue lamp"],
    ["z", "Undo removes the paste", "Field empty"],
  ] as const) {
    await walk.observe("12", name, appPage, async () => {
      await appPage.keyboard.press(`ControlOrMeta+${key}`);
      await expect(browserStripTab(browser, field)).toContainText(value);
      await expectShell();
    });
  }

  await selectPage(browser, notes);
  await focusPage(browser, green, 0);
  await appPage.keyboard.press("ControlOrMeta+a");
  await walk.observe("13", "Command+B makes the text bold and nothing else", appPage, async () => {
    await appPage.keyboard.press("ControlOrMeta+b");
    await expect(browserStripTab(browser, notes)).toContainText("Bold meeting");
    await appPage.waitForTimeout(reportWindow);
    await expectShell();
  });
});

test("reload", async ({ appPage, runtime, walk }) => {
  const { config } = await runtime.requestJSON<{
    config: Record<string, unknown> & { browser: Record<string, unknown> };
  }>("/api/settings/general");
  await runtime.requestJSON("/api/settings/general", {
    method: "PATCH",
    // The default is 30 minutes. The rule is the same, and only the wait is shorter.
    body: JSON.stringify({
      config: { ...config, browser: { ...config.browser, idle_tab_timeout: "10s" } },
    }),
  });
  site.serve(
    "/counter",
    browserRowPage(
      blue,
      `<script>
        sessionStorage.loads = Number(sessionStorage.loads ?? 0) + 1;
        document.title = "Load " + sessionStorage.loads;
      </script>`
    )
  );
  site.serve("/orders", browserRowPage(green));
  const { ids, workspaceId } = await openPages(appPage, runtime, "/counter", "/orders");
  const [counter = "", orders = ""] = ids;
  const browser = await showPage(appPage, runtime, counter);
  await focusPage(browser, blue);
  await watchReload(appPage);

  await walk.observe("14", "Command+R loads the page again", appPage, async () => {
    await expect(browserStripTab(browser, counter)).toContainText("Load 1");
    await appPage.keyboard.press("ControlOrMeta+r");
    await expect(browserStripTab(browser, counter)).toContainText("Load 2");
    await expectNoReload(appPage);
  });

  await browserPageOnScreen(browser, blue);
  await appPage.keyboard.press("ControlOrMeta+t");
  await expect(addressField(browser)).toBeFocused();
  await walk.observe("15", "Command+R on Start does nothing", appPage, async () => {
    await appPage.keyboard.press("ControlOrMeta+r");
    await expectNoReload(appPage);
    await expect(addressField(browser)).toBeVisible();
  });

  const closed = await startBrowserTestSite();
  const refused = closed.url("/");
  await closed.close();
  await selectPage(browser, counter);
  await browserPageOnScreen(browser, blue);
  await addressField(browser).fill(refused);
  await addressField(browser).press("Enter");
  const failure = browser.getByRole("heading", { name: "This page could not load" });
  await expect(failure).toBeVisible();
  await failure.click();
  await walk.observe("15", "Command+R on an error view keeps CompozyOS", appPage, async () => {
    await appPage.keyboard.press("ControlOrMeta+r");
    await expectNoReload(appPage);
    await expect(failure).toBeVisible();
  });

  const orderState = async () => {
    const { tabs } = await runtime.requestJSON<{ tabs: { tab_id: string; state?: string }[] }>(
      `/api/workspaces/${encodeURIComponent(workspaceId)}/browsers`
    );
    return tabs.find(({ tab_id }) => tab_id === orders)?.state;
  };
  // 10 s without use, and then one sweep of at most 10 s.
  await expect.poll(orderState, { timeout: 45_000 }).toBe("dormant");
  // The answer that wakes the page waits, so the page stays asleep on screen.
  const wake = createDeferred<void>();
  const wakeRequest = new RegExp(`/browsers/${orders}(?:\\?.*)?$`);
  await appPage.route(wakeRequest, async route => {
    await wake.promise;
    await route.continue();
  });
  try {
    await selectPage(browser, orders);
    await walk.observe("15", "Command+R on a page asleep keeps CompozyOS", appPage, async () => {
      await appPage.keyboard.press("ControlOrMeta+r");
      await expectNoReload(appPage);
      expect(await orderState()).toBe("dormant");
    });
  } finally {
    wake.resolve();
  }
  await walk.observe("15", "The page then wakes as usual", appPage, async () => {
    await browserPageOnScreen(browser, green);
    await expect(appPage.locator("html")).toHaveAttribute("data-walk-load", "first");
  });
});

test("changed shortcut", async ({ appPage, runtime, walk }) => {
  // This page shows each key that it receives, and cancels none.
  site.serve(
    "/keys",
    browserRowPage(
      blue,
      `<script>
        let count = 0;
        addEventListener("keydown", e => { if (/^Key[JK]$/.test(e.code)) document.title = "Key " + e.code.at(-1) + " " + ++count; });
      </script>`
    )
  );
  const { ids, workspaceId } = await openPages(appPage, runtime, "/keys");
  const [keys = ""] = ids;
  const browser = await showPage(appPage, runtime, keys);
  const strip = browserStripTab(browser, keys);
  const palette = commandPalette(appPage);
  const browserWindow = await windowID(browser);
  await watchReload(appPage);

  const settings = await openAppWindow(appPage, "Settings", "settings");
  await settingsOperatorSelectors(settings).shell.sectionLink("shortcuts").click();
  const recorder = settings.getByTestId("shortcut-recorder-palette.open");
  const settingsWindow = await windowID(settings);
  const saved = () =>
    appPage.waitForResponse(
      response =>
        new URL(response.url()).pathname === "/api/settings/window-manager" &&
        response.request().method() === "PATCH"
    );

  await recorder.click();
  const change = saved();
  await appPage.keyboard.press("ControlOrMeta+j");
  expect((await change).ok()).toBe(true);
  await walk.observe("16", "Settings shows the new shortcut", appPage, () =>
    expect(recorder).toContainText("J")
  );

  await showTab(appPage, runtime, workspaceId, browserWindow);
  await focusPage(browser, blue);
  await walk.observe("17", "Command+J opens the palette with no reload", appPage, async () => {
    await appPage.keyboard.press("ControlOrMeta+j");
    await expect(palette).toBeVisible();
    await expect(strip).toContainText("Key J 1");
    await expect(appPage.locator("html")).toHaveAttribute("data-walk-load", "first");
  });
  await appPage.keyboard.press("Escape");
  await expect(palette).toHaveCount(0);
  await focusPage(browser, blue);
  await walk.observe("17", "Command+K reaches only the page", appPage, async () => {
    await appPage.keyboard.press("ControlOrMeta+k");
    await expect(strip).toContainText("Key K 2");
    await appPage.waitForTimeout(reportWindow);
    await expect(palette).toHaveCount(0);
  });

  await showTab(appPage, runtime, workspaceId, settingsWindow);
  const reset = saved();
  await settings.getByTestId("shortcut-reset-palette.open").click();
  expect((await reset).ok()).toBe(true);
  await walk.observe("18", "Settings shows the default shortcut", appPage, () =>
    expect(recorder).toContainText("K")
  );
  await showTab(appPage, runtime, workspaceId, browserWindow);
  await focusPage(browser, blue);
  await walk.observe("18", "Command+K opens the palette again", appPage, async () => {
    await appPage.keyboard.press("ControlOrMeta+k");
    await expect(palette).toBeVisible();
  });
});
