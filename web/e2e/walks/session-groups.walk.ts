import type { Locator, Page } from "@playwright/test";

import {
  browserStripTab,
  sessionBrowser,
  startBrowserTestSite,
  toolOutput,
  type BrowserTestSite,
} from "../fixtures/browser-agent";
import { openAppWindow } from "../fixtures/os-navigation";
import type { BrowserRuntime } from "../fixtures/runtime";

import {
  browserClient,
  groupColor,
  openProject,
  restartDaemon,
  runCompozy,
  selectPage,
  setBrowserSettings,
  showPage,
  stripGroups,
  stripOrder,
  stripTab,
  stripTabs,
  type WireTab,
} from "./browser-steps";
import {
  browserSubagentRuntimeOptions,
  startDelegatingAgent,
  type DelegatingAgent,
} from "./browser-subagent";
import { expect, test } from "./walk";

// Web E2E-004 proves the groups with fixture pages. Here two real delegations own the pages.
const shopper = "groups-shopper";
const checkout = "groups-checkout";
const contrast = "groups-contrast";
const closeSweep = { timeout: 45_000 };

let site: BrowserTestSite;
let agent: DelegatingAgent | undefined;

test.use({
  // Without a limit, one action that cannot occur uses all the time of its test.
  actionTimeout: 60_000,
  runtimeOptions: browserSubagentRuntimeOptions({
    parents: [shopper],
    workers: [checkout, contrast],
  }),
});
test.beforeEach(async () => {
  agent = undefined;
  site = await startBrowserTestSite();
});
test.afterEach(async () => {
  await agent?.close();
  await site.close();
});

async function openParent(page: Page, runtime: BrowserRuntime) {
  const workspaceId = await openProject(page, runtime);
  agent = await startDelegatingAgent(page, runtime, workspaceId, shopper, "Review the shop");
  return {
    workspaceId,
    parent: agent,
    client: browserClient(runtime, workspaceId),
    browser: sessionBrowser(page, workspaceId, agent.sessionId),
  };
}

/** The button with the name of a group. */
const groupName = (browser: Locator, name: string, tabs: string) =>
  browser.getByRole("button", { name: new RegExp(`^${name}, ${tabs}(?:,|$)`) });

const idsOf = (tabs: readonly WireTab[]) => tabs.map(tab => tab.tab_id);
const placeOf = ({ tab_id, url, group, position }: WireTab) => ({
  tab_id,
  url,
  key: group.key,
  color: group.color,
  position,
});

test("group and recover pages", async ({ appPage, runtime, walk }) => {
  const { workspaceId, parent, client, browser } = await openParent(appPage, runtime);
  const one = await parent.delegate(checkout, "Checkout reviewer");
  const two = await parent.delegate(contrast, "Contrast reviewer");
  const first = [await one.open(site.url("/cart")), await one.open(site.url("/payment"))];
  const second = [await two.open(site.url("/orders")), await two.open(site.url("/stock"))];
  await parent.window.getByRole("button", { name: /^Browser, 4 tabs/ }).click();
  await expect(stripTabs(browser)).toHaveCount(4);
  const last = second[1] ?? "";
  await selectPage(browser, last);
  await expect(browserStripTab(browser, last)).toBeInViewport({ ratio: 1 });
  const own = await client.open(site.url("/notes"), { session_id: parent.sessionId });
  const sessionTabs = () => client.list({ session_id: parent.sessionId });
  await walk.observe(
    "1–4",
    "The operator's page is first and has no group. Each subagent has one group with its name, its count and its own color",
    appPage,
    async () => {
      await expect.poll(() => stripOrder(browser)).toEqual([own, ...first, ...second]);
      await expect(stripGroups(browser)).toHaveCount(2);
      await expect(groupName(browser, "Checkout reviewer", "2 tabs")).toBeVisible();
      await expect(groupName(browser, "Contrast reviewer", "2 tabs")).toBeVisible();
      expect(await groupColor(browser, "Checkout reviewer")).not.toBe(
        await groupColor(browser, "Contrast reviewer")
      );
      const tabs = await sessionTabs();
      expect(idsOf(tabs).sort()).toEqual([own, ...first, ...second].sort());
      const keys = tabs.map(tab => [tab.tab_id, tab.group.key]);
      const keyOf = Object.fromEntries(keys) as Record<string, string>;
      expect(keyOf[own]).toBe("operator");
      expect(new Set(first.map(id => keyOf[id])).size).toBe(1);
      expect(new Set(second.map(id => keyOf[id])).size).toBe(1);
      expect(new Set(Object.values(keyOf)).size).toBe(3);
    }
  );
  await walk.observe(
    "3 · active",
    "The active page at the end of the strip stays fully in view after the operator's page enters before it",
    appPage,
    async () => {
      await expect(stripTab(browser, last)).toHaveAttribute("aria-selected", "true");
      await expect(browserStripTab(browser, last)).toBeInViewport({ ratio: 1 });
    }
  );

  const color = await groupColor(browser, "Checkout reviewer");
  await runtime.requestJSON(`/api/workspaces/${workspaceId}/subagents/${one.subagentId}`, {
    method: "PATCH",
    body: JSON.stringify({ title: "Payment reviewer" }),
  });
  await walk.observe(
    "5",
    "A new name for the subagent changes the name of its group and keeps its color",
    appPage,
    async () => {
      await expect(groupName(browser, "Payment reviewer", "2 tabs")).toBeVisible();
      await expect(groupName(browser, "Checkout reviewer", "2 tabs")).toHaveCount(0);
      expect(await groupColor(browser, "Payment reviewer")).toBe(color);
    }
  );
  // The next steps use the name that the strip shows, also when the previous step failed.
  const name = (await groupName(browser, "Payment reviewer", "2 tabs").count())
    ? "Payment reviewer"
    : "Checkout reviewer";

  await selectPage(browser, own);
  await groupName(browser, name, "2 tabs").click();
  await browser.getByRole("button", { name: "All tabs", exact: true }).click();
  const all = appPage.getByRole("dialog", { name: "All tabs" });
  await walk.observe(
    "6",
    "The pages of the collapsed group leave the strip and stay in All tabs",
    appPage,
    async () => {
      expect(await stripOrder(browser)).toEqual([own, ...second]);
      const section = all.getByRole("region", { name });
      await expect(section.getByRole("button", { name: /^cart/ })).toBeVisible();
      await expect(section.getByRole("button", { name: /^payment/ })).toBeVisible();
    }
  );
  await appPage.keyboard.press("Escape");
  await expect(all).toHaveCount(0);
  await groupName(browser, name, "2 tabs").click();
  await expect(stripTabs(browser)).toHaveCount(5);

  await dragTab(appPage, browser, first[1] ?? "", first[0] ?? "");
  await walk.observe(
    "7 · move",
    "The page that moved is first in its group, and no other page moved",
    appPage,
    async () => {
      await expect.poll(() => stripOrder(browser)).toEqual([own, first[1], first[0], ...second]);
      await expect
        .poll(async () =>
          idsOf(
            (await sessionTabs())
              .filter(({ tab_id }) => first.includes(tab_id))
              .sort((a, b) => a.position - b.position)
          )
        )
        .toEqual([first[1], first[0]]);
    }
  );
  await stripTab(browser, second[1] ?? "").click({ button: "right" });
  await walk.observe(
    "7 · pin",
    "The menu of a page of an agent has no Pin, because only the operator's own pages can be pinned",
    appPage,
    async () => {
      await expect(appPage.getByRole("menuitem", { name: "Close group" })).toBeVisible();
      await expect(appPage.getByRole("menuitem", { name: "Pin", exact: true })).toHaveCount(0);
    }
  );
  await appPage.keyboard.press("Escape");
  const pinned = await client.open(site.url("/journal"), { session_id: parent.sessionId });
  await expect
    .poll(() => stripOrder(browser))
    .toEqual([own, pinned, first[1], first[0], ...second]);
  await stripTab(browser, pinned).click({ button: "right" });
  await appPage.getByRole("menuitem", { name: "Pin", exact: true }).click();
  await walk.observe(
    "7 · pin own",
    "The operator's page that was pinned is first, before the operator's other page and the groups",
    appPage,
    async () => {
      await expect(browserStripTab(browser, pinned)).toHaveAttribute("data-pinned", "");
      await expect
        .poll(() => stripOrder(browser))
        .toEqual([pinned, own, first[1], first[0], ...second]);
      expect(await client.find(pinned)).toMatchObject({ pinned: true });
    }
  );
  await client.close(pinned);
  await expect(stripTabs(browser)).toHaveCount(5);

  const held = second[0] ?? "";
  await selectPage(browser, held);
  const before = (await sessionTabs()).find(tab => tab.tab_id === held);
  toolOutput(await two.call("control", { tab_id: held, action: "take" }));
  await browser.getByRole("button", { name: "Take control", exact: true }).click();
  await expect(browser.getByText("You have control.")).toBeVisible();
  await browser.getByRole("button", { name: "Return to agent" }).click();
  await walk.observe(
    "8",
    "After the operator takes and returns control, the page is in the same group and position",
    appPage,
    async () => {
      await expect(browser.getByRole("button", { name: "Return to agent" })).toHaveCount(0);
      const tab = (await sessionTabs()).find(({ tab_id }) => tab_id === held);
      expect(tab?.group).toEqual(before?.group);
      expect(tab?.position).toBe(before?.position);
      expect(await stripOrder(browser)).toEqual([own, first[1], first[0], ...second]);
    }
  );

  const saved = (await sessionTabs()).filter(tab => first.includes(tab.tab_id)).map(placeOf);
  await groupName(browser, name, "2 tabs").click({ button: "right" });
  await appPage.getByRole("menuitem", { name: "Close group" }).click();
  await walk.observe(
    "9",
    "The group closes. The other group and the operator's page stay",
    appPage,
    async () => {
      await expect(stripGroups(browser)).toHaveCount(1);
      expect(await stripOrder(browser)).toEqual([own, ...second]);
      await expect.poll(async () => (await sessionTabs()).length).toBe(3);
    }
  );
  await stripTab(browser, own).click();
  await appPage.keyboard.press("ControlOrMeta+Shift+T");
  await expect(groupName(browser, name, "1 tab")).toBeVisible();
  await appPage.keyboard.press("ControlOrMeta+Shift+T");
  await walk.observe(
    "10",
    "Two uses of the shortcut return both pages with the same ids, addresses, positions and color",
    appPage,
    async () => {
      await expect(groupName(browser, name, "2 tabs")).toBeVisible();
      expect(await stripOrder(browser)).toEqual([own, first[1], first[0], ...second]);
      const returned = (await sessionTabs()).filter(tab => first.includes(tab.tab_id));
      expect(returned.map(placeOf).sort(byId)).toEqual(saved.sort(byId));
      expect(await groupColor(browser, name)).toBe(color);
    }
  );

  const listed = async () => {
    const { tabs } = await runCompozy<{ tabs: WireTab[] }>(
      runtime,
      "browser",
      "list",
      "--workspace",
      workspaceId,
      "--session",
      parent.sessionId
    );
    return tabs.map(placeOf).sort(byId);
  };
  const order = await stripOrder(browser);
  const colors = [await groupColor(browser, name), await groupColor(browser, "Contrast reviewer")];
  const command = await listed();
  await walk.observe(
    "11",
    "The command gives the pages, the groups and the colors of the strip",
    appPage,
    async () => {
      expect(command.map(tab => tab.tab_id)).toEqual([...order].sort());
      expect(command).toEqual((await sessionTabs()).map(placeOf).sort(byId));
    }
  );
  await parent.close();
  agent = undefined;
  await restartDaemon(appPage, runtime);
  await showPage(appPage, runtime, own);
  await walk.observe(
    "11 · restart",
    "After a restart, the command and the strip give the same ids, order and colors",
    appPage,
    async () => {
      expect(await listed()).toEqual(command);
      await expect.poll(() => stripOrder(browser)).toEqual(order);
      expect([
        await groupColor(browser, name),
        await groupColor(browser, "Contrast reviewer"),
      ]).toEqual(colors);
    }
  );

  const loose = await client.open(site.url("/journal"));
  const workspaceBrowser = appPage.locator(
    `[data-slot="os-window-surface"][data-app="browser"][data-instance-key="${workspaceId}"]`
  );
  await openAppWindow(appPage, "Browser", "browser");
  await walk.observe(
    "12",
    "Browser from the dock shows only the workspace page, and the session keeps its pages",
    appPage,
    async () => {
      await expect(workspaceBrowser).toBeVisible();
      await expect.poll(() => stripOrder(workspaceBrowser)).toEqual([loose]);
      expect(idsOf(await sessionTabs()).sort()).toEqual([...order].sort());
    }
  );
});

const byId = (a: { tab_id: string }, b: { tab_id: string }) => a.tab_id.localeCompare(b.tab_id);

/** Drags one page before another page of its group. */
async function dragTab(page: Page, browser: Locator, tabId: string, beforeId: string) {
  const from = await browserStripTab(browser, tabId).boundingBox();
  const to = await browserStripTab(browser, beforeId).boundingBox();
  if (!from || !to) throw new Error("The strip does not show both pages.");
  const y = from.y + from.height / 2;
  await page.mouse.move(from.x + from.width / 2, y);
  await page.mouse.down();
  await page.mouse.move(to.x + to.width / 2, y, { steps: 8 });
  await page.mouse.move(to.x + 4, y, { steps: 4 });
  await page.mouse.up();
}

test("sleep and restore a group", async ({ appPage, runtime, walk }) => {
  const previous = await setBrowserSettings(runtime, {
    finished_tab_timeout: "5s",
    idle_tab_timeout: "30m",
  });
  const { workspaceId, parent, client, browser } = await openParent(appPage, runtime);
  const worker = await parent.delegate(checkout, "Checkout reviewer");
  const visible = await worker.open(site.url("/cart"));
  const hidden = await worker.open(site.url("/payment"));
  await parent.window.getByRole("button", { name: /^Browser, 2 tabs/ }).click();
  await selectPage(browser, visible);
  const before = await client.find(hidden);
  const stateOf = async (tabId: string) => (await client.find(tabId))?.state;

  await worker.finish();
  await expect.poll(() => stateOf(hidden), closeSweep).toBe("dormant");
  await walk.observe(
    "2–4",
    "After the subagent ends, only the hidden page sleeps, and the command lists only that page",
    appPage,
    async () => {
      const { tabs } = await runCompozy<{ tabs: WireTab[] }>(
        runtime,
        "browser",
        "list",
        "--workspace",
        workspaceId,
        "--session",
        parent.sessionId,
        "--state",
        "asleep"
      );
      expect(idsOf(tabs)).toEqual([hidden]);
      expect(await stateOf(visible)).toBe("ready");
      await expect(stripTab(browser, visible)).toHaveAttribute("aria-selected", "true");
    }
  );

  // New work first. If not, the page that becomes hidden sleeps 5 seconds after the selection.
  await worker.startTask();
  await selectPage(browser, hidden);
  await walk.observe(
    "4 · return",
    "The page that slept returns with the same id, address and group",
    appPage,
    async () => {
      await expect.poll(() => stateOf(hidden)).toBe("ready");
      const tab = await client.find(hidden);
      expect(tab && placeOf(tab)).toEqual(before && placeOf(before));
    }
  );

  const ended = Date.now();
  await worker.finish();
  await worker.startTask();
  const restarted = Date.now() - ended;
  // The delay is 5 seconds, and a cleanup cycle comes at most 5 seconds after it.
  await appPage.waitForTimeout(15_000);
  await walk.observe(
    "5",
    "A new task before the delay ends keeps the hidden page awake",
    appPage,
    async () => {
      expect(restarted, "The new task must start before the delay ends").toBeLessThan(5_000);
      expect(await stateOf(visible)).toBe("ready");
      expect(await stateOf(hidden)).toBe("ready");
    }
  );

  await worker.finish();
  await parent.close();
  agent = undefined;
  await client.session(parent.sessionId, "/prompt/cancel");
  await client.session(parent.sessionId, "/archive?stop=true&with_children=true");
  await walk.observe(
    "6",
    "The archive of the parent closes its Browser window, and its pages leave the workspace list",
    appPage,
    async () => {
      await expect(browser).toHaveCount(0);
      expect(await client.list()).toEqual([]);
    }
  );
  await client.session(parent.sessionId, "/unarchive");
  await walk.observe(
    "7",
    "The session returns with its pages asleep and with the same ids",
    appPage,
    async () => {
      await expect
        .poll(async () => idsOf(await client.list()).sort())
        .toEqual([visible, hidden].sort());
      expect((await client.list()).map(tab => tab.state)).toEqual(["dormant", "dormant"]);
    }
  );
  await setBrowserSettings(runtime, previous);
  await showPage(appPage, runtime, visible);
  await walk.observe(
    "7 · return",
    "A page of the session that returned wakes in the same group",
    appPage,
    async () => {
      await expect.poll(() => stateOf(visible)).toBe("ready");
      await expect(groupName(browser, "Checkout reviewer", "2 tabs")).toBeVisible();
    }
  );
});

// The list can arrive after the window names its active tab.
test("the active tab at 390 px", async ({ appPage, runtime, walk }) => {
  const client = browserClient(runtime, await openProject(appPage, runtime));
  const ids: string[] = [];
  for (const page of ["cart", "payment", "orders", "stock", "notes", "receipt", "returns", "help"])
    ids.push(await client.open(site.url(`/${page}`)));
  await appPage.setViewportSize({ width: 390, height: 844 });
  for (const [step, index] of [
    ["last page", ids.length - 1],
    ["first page", 0],
    ["page in the middle", 4],
  ] as const) {
    const active = ids[index] ?? "";
    const browser = await showPage(appPage, runtime, active);
    await walk.observe(
      `390 px · ${step}`,
      "The strip shows the active tab when the list arrives",
      appPage,
      async () => {
        await expect(stripTabs(browser)).toHaveCount(ids.length);
        await expect(stripTab(browser, active)).toBeInViewport({ ratio: 0.9 });
      }
    );
  }
});
