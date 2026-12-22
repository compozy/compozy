import path from "node:path";

import {
  browserAgentRuntimeOptions,
  browserStripTab,
  sessionBrowser,
  startBrowserTestSite,
  toolOutput,
} from "../fixtures/browser-agent";
import {
  connectHostedMcpClient,
  readHostedMcpDescriptor,
  teardownHostedMcp,
} from "../fixtures/hosted-mcp";
import { sessionWindow } from "../fixtures/os-navigation";
import { createNamedSessionForAgent } from "../fixtures/os-shell-helpers";
import { sessionWindowSelectors } from "../fixtures/selectors";
import { ensureProjectWorkspace } from "../fixtures/workspace";
import { expect, test } from "./walk";

const agentName = "watch-reviewer";
test.use({ runtimeOptions: browserAgentRuntimeOptions(agentName) });

interface Tab {
  tab_id: string;
  monitor_pinned?: boolean;
  state: string;
  control: { owner: string };
}

test("BR-browser-wake-on-error · an idle pin and an operator close", async ({
  appPage,
  runtime,
  walk,
}) => {
  const paths = runtime.paths;
  if (!paths) throw new Error("The monitor walk requires an isolated runtime.");
  await appPage.setViewportSize({ width: 1440, height: 900 });
  await ensureProjectWorkspace(appPage, runtime);
  const workspace = await runtime.resolveWorkspace(paths.workspaceDir);
  const root = `/api/workspaces/${workspace.id}`;
  const { config } = await runtime.requestJSON<{
    config: Record<string, unknown> & { browser: Record<string, unknown> };
  }>("/api/settings/general");
  await runtime.requestJSON("/api/settings/general", {
    method: "PATCH",
    body: JSON.stringify({
      config: { ...config, browser: { ...config.browser, idle_tab_timeout: "10s" } },
    }),
  });

  // Keep the turn active. The public queue then contains the wake as the agent will receive it.
  const session = await createNamedSessionForAgent(
    runtime,
    workspace.id,
    "Watch the orders",
    agentName
  );
  const owner = `${root}/sessions/${session.id}`;
  await appPage.goto(runtime.url(`/agents/${agentName}/sessions/${session.id}`));
  const conversation = sessionWindow(appPage, session.id);
  const { composerTextarea } = sessionWindowSelectors(conversation, appPage);
  await composerTextarea.fill("hold browser turn");
  await composerTextarea.press("Enter");
  await expect(conversation.getByText("browser agent ready")).toBeVisible();
  // BrowserAgent.call accepts only Browser tools. Use the same hosted connection for monitor_create.
  const descriptor = await readHostedMcpDescriptor(
    path.join(paths.homeDir, "logs", "acpmock", `${agentName}.jsonl`)
  );
  const connection = await connectHostedMcpClient(descriptor);
  try {
    const site = await startBrowserTestSite();
    try {
      const open = async (pathname: string) =>
        toolOutput<{ tab_id: string }>(
          await connection.client.callTool({
            name: "compozy__browser_open",
            arguments: { url: site.url(pathname), reveal: false },
          })
        ).tab_id;
      const id = await open("/orders");
      const { monitor } = toolOutput<{ monitor: { monitor_id: string; session_id: string } }>(
        await connection.client.callTool({
          name: "compozy__monitor_create",
          arguments: {
            kind: "browser",
            tab_id: id,
            until: "http_error",
            status_min: 503,
            description: "Watch for an unavailable order service",
          },
        })
      );
      expect(monitor.session_id).toBe(session.id);
      // Open the unmonitored page last. Its sleep proves that a real sweep reached both pages.
      const other = await open("/account");
      const readTabs = async () =>
        (await runtime.requestJSON<{ tabs: Tab[] }>(`${root}/browsers`)).tabs;
      const browser = sessionBrowser(appPage, workspace.id, session.id);
      await expect(browser).toHaveCount(0);
      const receipt = await appPage.context().newPage();
      try {
        await receipt.goto(runtime.url(`${root}/browsers`));
        await walk.observe(
          "3",
          "The unattended tab with a monitor stays awake when its newer peer sleeps.",
          receipt,
          async () => {
            const unattendedSince = Date.now();
            await expect
              .poll(async () => {
                expect((await readTabs()).find(t => t.tab_id === id)).toMatchObject({
                  state: "ready",
                  monitor_pinned: true,
                });
                return Date.now() - unattendedSince;
              })
              .toBeGreaterThanOrEqual(10_000);
            await expect
              .poll(async () => (await readTabs()).find(t => t.tab_id === other)?.state)
              .toBe("dormant");
            await receipt.goto(runtime.url(`${root}/browsers`));
            const tabs = await readTabs();
            expect(tabs.find(t => t.tab_id === id)).toMatchObject({
              state: "ready",
              monitor_pinned: true,
              control: { owner: "unclaimed" },
            });
          }
        );
        await appPage.bringToFront();
        await conversation.getByRole("button", { name: /^Browser, 2 tabs/ }).click();
        const tab = browserStripTab(browser, id);
        await tab.hover();
        await tab.getByRole("button", { name: "Close tab" }).click();
        await expect(tab).toHaveCount(0);
        await walk.observe(
          "5a",
          "The operator close fires the remaining HTTP monitor with browser_closed.",
          receipt,
          async () => {
            const route = `${owner}/monitors`;
            await expect
              .poll(async () => {
                const { monitors } = await runtime.requestJSON<{
                  monitors: { monitor_id: string; reason?: string; status: string }[];
                }>(route);
                return monitors.find(item => item.monitor_id === monitor.monitor_id);
              })
              .toMatchObject({ reason: "browser_closed", status: "fired" });
            await receipt.goto(runtime.url(route));
          }
        );
        await walk.observe(
          "5b",
          "The owning session receives one wake for this tab with closed_by_user.",
          receipt,
          async () => {
            const route = `${owner}/prompt/queue`;
            await receipt.goto(runtime.url(route));
            const { inputs } = await runtime.requestJSON<{
              inputs: { session_id: string; text: string }[];
            }>(route);
            const wakes = inputs.filter(
              row =>
                row.session_id === session.id &&
                row.text.includes(`<monitor-id>${monitor.monitor_id}</monitor-id>`)
            );
            expect(wakes).toHaveLength(1);
            expect(wakes[0]?.text).toContain(`<tab-id>${id}</tab-id>`);
            expect(wakes[0]?.text).toContain("<close-reason>closed_by_user</close-reason>");
          }
        );
      } finally {
        await receipt.close();
      }
    } finally {
      await site.close();
    }
  } finally {
    await teardownHostedMcp(connection, undefined);
  }
});
