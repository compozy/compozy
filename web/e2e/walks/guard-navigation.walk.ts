import {
  browserAgentRuntimeOptions,
  browserPageOnScreen,
  browserRowPage,
  browserStripTab,
  clickBrowserRow,
  sessionBrowser,
  startBrowserAgent,
  startBrowserTestSite,
} from "../fixtures/browser-agent";
import { ensureProjectWorkspace } from "../fixtures/workspace";
import { expect, test } from "./walk";

const agentName = "guard-reviewer";
const idleSeconds = 10;
const green = "#15803d";

test.use({ runtimeOptions: browserAgentRuntimeOptions(agentName) });

test("BR-browser-guard-navigation · 50 · a persistent tab sleeps without a close", async ({
  appPage,
  runtime,
  walk,
}) => {
  if (!runtime.paths) throw new Error("The guard walk requires an isolated runtime.");
  await appPage.setViewportSize({ width: 1440, height: 900 });
  await ensureProjectWorkspace(appPage, runtime);
  const workspace = await runtime.resolveWorkspace(runtime.paths.workspaceDir);
  const root = `/api/workspaces/${workspace.id}`;
  const { config } = await runtime.requestJSON<{
    config: Record<string, unknown> & { browser: Record<string, unknown> };
  }>("/api/settings/general");
  await runtime.requestJSON("/api/settings/general", {
    method: "PATCH",
    body: JSON.stringify({
      config: { ...config, browser: { ...config.browser, idle_tab_timeout: `${idleSeconds}s` } },
    }),
  });
  const site = await startBrowserTestSite();
  try {
    site.serve(
      "/guard",
      browserRowPage(
        green,
        `<button onclick="document.title=performance.now() > ${idleSeconds * 1000} ? 'Still active' : 'Reloaded'">Check page</button>`
      )
    );
    const agent = await startBrowserAgent(appPage, runtime, workspace.id, agentName, {
      name: "Navigation check",
    });
    try {
      const browser = sessionBrowser(appPage, workspace.id, agent.sessionId);
      const id = await agent.open(site.url("/guard"), { reveal: true });
      const source = browserStripTab(browser, id);
      const canvas = await browserPageOnScreen(browser, green);
      const read = async () => {
        const { tabs } = await runtime.requestJSON<{
          tabs: { tab_id: string; state: string; title: string }[];
        }>(`${root}/browsers`);
        return tabs.filter(tab => tab.tab_id === id);
      };
      const visibleSince = Date.now();
      await walk.observe(
        "50a",
        "The visible page still responds after the idle period.",
        appPage,
        async () => {
          await expect
            .poll(async () => {
              const [tab] = await read();
              expect(tab?.state).toBe("ready");
              return Date.now() - visibleSince;
            })
            .toBeGreaterThan(idleSeconds * 1000);
          await clickBrowserRow(canvas, 0);
          await expect(source).toContainText("Still active");
        }
      );
      await browser.getByRole("button", { name: "More", exact: true }).click();
      await appPage.getByRole("menuitem", { name: "Release control", exact: true }).click();
      const toggle = agent.window.getByRole("button", { name: /^Browser, 1 tab/ });
      await toggle.click();
      await walk.observe(
        "50b",
        "The session hides the Browser and its only viewer.",
        appPage,
        async () => {
          await expect(browser).toHaveCount(0);
          await expect(toggle).toHaveAttribute("aria-pressed", "false");
        }
      );

      // Listing is passive. A read of one tab would wake it.
      await walk.observe("50c", "One sleeping tab retains the original ID.", appPage, async () => {
        const hiddenSince = Date.now();
        await expect
          .poll(async () => {
            expect(await read()).toHaveLength(1);
            return Date.now() - hiddenSince;
          })
          .toBeGreaterThanOrEqual(idleSeconds * 1000);
        // The first sweep after the idle threshold puts the page to sleep.
        await expect
          .poll(read)
          .toEqual([expect.objectContaining({ tab_id: id, state: "dormant" })]);
        await appPage.goto(runtime.url(`${root}/browsers?state=asleep`));
        await expect(appPage.locator("body")).toContainText(id);
      });
      await walk.observe(
        "50d",
        "The original tab has Journal entries and no close.",
        appPage,
        async () => {
          const route = `${root}/browser-journal?tab_id=${id}&limit=100`;
          await appPage.goto(runtime.url(route));
          const journal = await runtime.requestJSON<{
            entries: { tab_id: string; kind: string }[];
            next_cursor: string;
          }>(route);
          expect(journal.entries.some(entry => entry.tab_id === id)).toBe(true);
          expect(journal.next_cursor).toBeFalsy();
          expect(journal.entries.filter(entry => entry.kind === "close")).toEqual([]);
        }
      );
    } finally {
      await agent.close();
    }
  } finally {
    await site.close();
  }
});
