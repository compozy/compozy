import type { Locator } from "@playwright/test";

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
import { sessionWindow } from "../fixtures/os-navigation";
import { createNamedSessionForAgent } from "../fixtures/os-shell-helpers";
import {
  activeDesktop,
  browserClientId,
  executeWindowManagerCommand,
  nodeWindowIds,
  runWindowManagerCLI,
  tabForWindow,
  windowManagerClient,
  windowManagerSnapshot,
} from "../fixtures/os-shell-wm";
import {
  browserSubagentRuntimeOptions,
  startDelegatingAgent,
  type BrowserSubagent,
  type DelegatingAgent,
} from "./browser-subagent";
import { browserButton, openWalkProject, runCompozy, type OpenBrowserTab } from "./session-browser";
import { expect, test } from "./walk";

const parentAgent = "browser-walk-lead";
const worker = "browser-walk-reviewer";
const green = "#15803d";
const composerText = "The total 1234567890 is not the total of the receipt";
const fieldText = "221B Baker Street 0987654321";

let site: BrowserTestSite;
let parent: DelegatingAgent | undefined;

test.use({
  runtimeOptions: browserSubagentRuntimeOptions({ parents: [parentAgent], workers: [worker] }),
});
test.beforeEach(async ({ appPage }) => {
  parent = undefined;
  site = await startBrowserTestSite();
  await appPage.setViewportSize({ width: 1440, height: 900 });
});
test.afterEach(async () => {
  await parent?.close();
  await site.close();
});

const address = (browser: Locator) => browser.getByRole("combobox", { name: "Address" });
const selectedTab = (browser: Locator, tabId: string) =>
  expect(browserStripTab(browser, tabId).getByRole("tab")).toHaveAttribute("aria-selected", "true");

test("work in the background", async ({ appPage, runtime, walk }) => {
  const workspaceId = await openWalkProject(appPage, runtime);
  parent = await startDelegatingAgent(
    appPage,
    runtime,
    workspaceId,
    parentAgent,
    "Check the checkout"
  );
  const { composer, sessionId, window } = parent;
  const clientId = await browserClientId(appPage);
  const layout = async () => {
    const { desktops, windows } = await windowManagerSnapshot(runtime, workspaceId);
    const client = await windowManagerClient(runtime, workspaceId, clientId);
    return {
      windows: Object.keys(windows),
      tabs: desktops.map(({ id, tabs }) => [id, tabs.map(({ root }) => nodeWindowIds(root))]),
      desktop: client.active_desktop_id,
      focusOrder: client.focus_order,
    };
  };
  const before = await layout();
  const subagent = await parent.delegate(worker, "Checkout reviewer");
  site.serve("/address", '<h1>address</h1><input aria-label="Delivery address">');

  await composer.click();
  // Both sequences are in progress together: the operator types while the subagent opens and types.
  const typing = appPage.keyboard.type(composerText, { delay: 250 });
  const cart = await subagent.open(site.url("/cart"));
  const receipt = await subagent.open(site.url("/receipt"));
  const form = await subagent.open(site.url("/address"));
  const field = { tab_id: form, selector: "input" };
  toolOutput(await subagent.call("act", { ...field, action: "click" }));
  toolOutput(await subagent.call("act", { ...field, action: "type", text: fieldText }));
  const snapshot = await subagent.call("snapshot", { tab_id: form });
  await typing;
  const pages = [cart, receipt, form];

  await walk.observe(
    "5 field of the subagent",
    "A fresh snapshot has the exact sequence of the subagent.",
    appPage,
    async () => expect(JSON.stringify(toolOutput(snapshot))).toContain(fieldText)
  );
  await walk.observe(
    "6 composer",
    "The composer has the exact sequence of the operator and keeps the focus.",
    appPage,
    async () => {
      await expect(composer).toHaveText(composerText);
      await expect(composer).toBeFocused();
    }
  );
  await walk.observe(
    "6 windows",
    "The windows, their order, the active desktop and the focus order did not change.",
    appPage,
    async () => expect(await layout()).toEqual(before)
  );

  const listed = await runCompozy<{ tabs: OpenBrowserTab[] }>(
    runtime,
    "browser",
    "list",
    "--workspace",
    workspaceId,
    "--session",
    sessionId,
    "--json"
  );
  await walk.observe(
    "7 command line",
    "The list of the parent session has the three pages in the group of the subagent.",
    appPage,
    async () => {
      expect(listed.tabs.map(tab => tab.tab_id).sort()).toEqual([...pages].sort());
      expect([...new Set(listed.tabs.map(tab => tab.group?.label))]).toEqual(["Checkout reviewer"]);
    }
  );

  await browserButton(window).click();
  const browser = sessionBrowser(appPage, workspaceId, sessionId);
  await walk.observe(
    "8 one strip",
    "The Browser of the parent session has one tab strip with the three pages.",
    appPage,
    async () => {
      await expect(browser.locator('[data-slot="tab-strip"]')).toHaveCount(1);
      await expect(browser.locator('[data-slot="tab-strip-tab"]')).toHaveCount(3);
      for (const tabId of pages) await expect(browserStripTab(browser, tabId)).toBeVisible();
    }
  );

  const other = await createNamedSessionForAgent(
    runtime,
    workspaceId,
    "Write the release note",
    parentAgent
  );
  await appPage.goto(runtime.url(`/agents/${parentAgent}/sessions/${other.id}`), {
    waitUntil: "domcontentloaded",
  });
  const otherWindow = sessionWindow(appPage, other.id);
  await expect(browserButton(otherWindow)).toHaveAccessibleName("Browser");
  await browserButton(otherWindow).click();
  const otherBrowser = sessionBrowser(appPage, workspaceId, other.id);
  await walk.observe(
    "9 other session",
    "The Browser of another session has none of the pages.",
    appPage,
    async () => {
      await expect(otherBrowser).toBeVisible();
      for (const tabId of pages) {
        await expect(browserStripTab(otherBrowser, tabId)).toHaveCount(0);
      }
    }
  );
});

test("request a page", async ({ appPage, runtime, walk }) => {
  const workspaceId = await openWalkProject(appPage, runtime);
  parent = await startDelegatingAgent(
    appPage,
    runtime,
    workspaceId,
    parentAgent,
    "Check the checkout"
  );
  const { composer, sessionId, window, windowId } = parent;
  const button = browserButton(window);
  const browser = sessionBrowser(appPage, workspaceId, sessionId);
  const subagent = await parent.delegate(worker, "Checkout reviewer");
  site.serve("/cart", browserRowPage(green, "<button>Pay</button>"));
  let count = 0;
  const reveal = async (from: BrowserSubagent, pathname: string) => {
    const tabId = await from.open(site.url(pathname), { reveal: true });
    count += 1;
    return tabId;
  };
  /** The operator's screen knows the new page, so a window for it would be open now. */
  const countOnScreen = () =>
    expect(button).toHaveAccessibleName(new RegExp(`^Browser, ${count} tabs?`));

  await composer.click();
  await appPage.keyboard.type("The total ");
  const cart = await reveal(subagent, "/cart");
  await walk.observe(
    "2 page beside the conversation",
    "The page appears beside the conversation.",
    appPage,
    async () => {
      await selectedTab(browser, cart);
      await expect(window).toBeVisible();
      const tab = tabForWindow(await windowManagerSnapshot(runtime, workspaceId), windowId);
      expect(tab && nodeWindowIds(tab.root)).toHaveLength(2);
    }
  );
  await appPage.keyboard.type("is wrong");
  await walk.observe("3 typing", "The next characters reach the composer.", appPage, async () => {
    await expect(composer).toHaveText("The total is wrong");
    await expect(composer).toBeFocused();
  });

  toolOutput(await subagent.call("control", { tab_id: cart, action: "take" }));
  await browser.getByRole("button", { name: "Take control", exact: true }).click();
  await expect(browser.getByRole("status").filter({ hasText: "You have control." })).toBeVisible();
  // The page counts as used only after the operator works on it.
  await clickBrowserRow(await browserPageOnScreen(browser, green), 0);
  const receipt = await reveal(subagent, "/receipt");
  await expect(browserStripTab(browser, receipt)).toBeVisible();
  await walk.observe(
    "4 controlled page",
    "The page that the operator controls stays on the screen.",
    appPage,
    async () => {
      await selectedTab(browser, cart);
      await expect(address(browser)).toHaveValue(site.url("/cart"));
    }
  );

  await browser.getByRole("button", { name: "Return to agent" }).click();
  await expect(browser.getByRole("button", { name: "Return to agent" })).toHaveCount(0);
  await address(browser).click();
  await address(browser).fill("example.org/dra");
  const orders = await reveal(subagent, "/orders");
  await expect(browserStripTab(browser, orders)).toBeVisible();
  await walk.observe(
    "5 address draft",
    "The address draft and its focus stay after the request.",
    appPage,
    async () => {
      await expect(address(browser)).toHaveValue("example.org/dra");
      await expect(address(browser)).toBeFocused();
    }
  );

  await appPage.keyboard.press("Escape");
  await button.click();
  await expect(browser).toHaveCount(0);
  await reveal(subagent, "/coupon");
  await walk.observe(
    "6 closed window",
    "The window stays closed for a request in the same turn.",
    appPage,
    async () => {
      await countOnScreen();
      await expect(browser).toHaveCount(0);
    }
  );

  await subagent.finish();
  const clientId = await browserClientId(appPage);
  const home = (await windowManagerClient(runtime, workspaceId, clientId)).active_desktop_id;
  const { snapshot } = await executeWindowManagerCommand(runtime, workspaceId, {
    commandId: "desktop.create",
    payload: { desktop_id: "", name: "Other work" },
  });
  const other = snapshot.desktops.find(({ id }) => id !== home);
  if (!other) throw new Error("desktop.create must return the created desktop.");
  await expect(activeDesktop(appPage, other.id)).toBeAttached();
  const switchDesktop = async (id: string) => {
    await runWindowManagerCLI(runtime, [
      "desktop",
      "switch",
      "--workspace",
      workspaceId,
      "--revision",
      String((await windowManagerSnapshot(runtime, workspaceId)).revision),
      "--client",
      clientId,
      "--id",
      id,
    ]);
    await expect
      .poll(
        async () => (await windowManagerClient(runtime, workspaceId, clientId)).active_desktop_id
      )
      .toBe(id);
  };
  await switchDesktop(other.id);
  await expect(window).toBeHidden();
  await subagent.startTask();
  const hidden = await reveal(subagent, "/hidden");
  await walk.observe(
    "7 hidden parent",
    "A request in a new turn does not change the active desktop and opens no Browser.",
    appPage,
    async () => {
      // A reveal has no delay. Two seconds give a wrong window the time to appear.
      await appPage.waitForTimeout(2_000);
      const client = await windowManagerClient(runtime, workspaceId, clientId);
      expect(client.active_desktop_id).toBe(other.id);
      await expect(browser).toHaveCount(0);
    }
  );

  await switchDesktop(home);
  await expect(window).toBeVisible();
  await appPage.reload({ waitUntil: "domcontentloaded" });
  await walk.observe(
    "8 reconnect",
    "The missed request opens no window after the operator returns and reconnects.",
    appPage,
    async () => {
      await countOnScreen();
      await expect(browser).toHaveCount(0);
    }
  );

  await button.click();
  await walk.observe(
    "9 manual open",
    "The Browser that the operator opens has the new pages.",
    appPage,
    async () => {
      await expect(browser.locator('[data-slot="tab-strip-tab"]')).toHaveCount(count);
      await expect(browserStripTab(browser, hidden)).toBeVisible();
    }
  );
  for (const { tab_id: tabId } of (
    await runtime.requestJSON<{ tabs: OpenBrowserTab[] }>(
      `/api/workspaces/${workspaceId}/browsers?session_id=${sessionId}`
    )
  ).tabs) {
    const tab = browserStripTab(browser, tabId);
    await tab.hover();
    await tab.getByRole("button", { name: "Close tab" }).click();
    await expect(tab).toHaveCount(0);
  }
  await walk.observe(
    "9 closed pages",
    "The header shows no number after the operator closes each page.",
    appPage,
    () => expect(button).toHaveAccessibleName(/^Browser(?!, \d)/)
  );
});
