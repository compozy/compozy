import { createServer } from "node:http";
import path from "node:path";
import { fileURLToPath } from "node:url";

import type { Locator, Page } from "@playwright/test";

import {
  connectHostedMcpClient,
  readHostedMcpDescriptor,
  teardownHostedMcp,
  type HostedMcpConnection,
} from "./hosted-mcp";
import { sessionWindow, windowID } from "./os-navigation";
import type { BrowserRuntime } from "./runtime";
import { sessionWindowSelectors } from "./selectors";
import { expect } from "./test";

const repoRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "../../..");
const loopback = "127.0.0.1";

/** Each agent has one session: its diagnostics file names the tools of the first one only. */
export function browserAgentRuntimeOptions(...agentNames: string[]) {
  return {
    chromium: true,
    seed: {
      mockAgents: agentNames.map(agentName => ({
        agentName,
        fixtureAgent: "browser-agent",
        fixturePath: path.join(
          repoRoot,
          "internal/testutil/acpmock/testdata/browser_agent_fixture.json"
        ),
      })),
    },
  };
}

export interface BrowserTestSite {
  url(pathname: string): string;
  close(): Promise<void>;
}

/** Real pages for the daemon's Chromium. The title of each page is its path. */
export async function startBrowserTestSite(): Promise<BrowserTestSite> {
  const server = createServer((request, response) => {
    const title = (request.url ?? "/").replace(/[^a-z]/g, "");
    response.writeHead(200, { "content-type": "text/html; charset=utf-8" });
    response.end(`<!doctype html><title>${title}</title><h1>${title}</h1>`);
  });
  await new Promise<void>((resolve, reject) => {
    server.once("error", reject);
    server.listen(0, loopback, resolve);
  });
  const address = server.address();
  if (address === null || typeof address === "string") {
    server.close();
    throw new Error("The browser test site has no port.");
  }
  return {
    url: pathname => `http://${loopback}:${address.port}${pathname}`,
    close: () =>
      new Promise((resolve, reject) => {
        server.close(error => (error ? reject(error) : resolve()));
        server.closeAllConnections();
      }),
  };
}

type ToolResult = Awaited<ReturnType<HostedMcpConnection["client"]["callTool"]>>;

/** An agent in a turn that does not end, and its session on the operator's screen. */
export interface BrowserAgent {
  sessionId: string;
  window: Locator;
  windowId: string;
  composer: Locator;
  /** Calls a Browser tool as this session's agent. */
  call(tool: string, args: Record<string, unknown>): Promise<ToolResult>;
  /** Opens a page and returns its tab id. */
  open(url: string, options?: { reveal: boolean }): Promise<string>;
  close(): Promise<void>;
}

/** The name and the parent of an agent's session. A child uses the Browser of its parent. */
export interface BrowserAgentSession {
  name?: string;
  parentSessionId?: string;
}

export async function startBrowserAgent(
  page: Page,
  runtime: BrowserRuntime,
  workspaceId: string,
  agentName: string,
  { name, parentSessionId }: BrowserAgentSession = {}
): Promise<BrowserAgent> {
  if (!runtime.paths) throw new Error("Browser agent E2E requires a launch-mode runtime.");
  const { session } = await runtime.requestJSON<{ session: { id: string } }>("/api/sessions", {
    method: "POST",
    body: JSON.stringify({
      agent_name: agentName,
      workspace: workspaceId,
      name,
      parent_session_id: parentSessionId,
    }),
  });
  await page.goto(runtime.url(`/agents/${agentName}/sessions/${session.id}`), {
    waitUntil: "domcontentloaded",
  });
  const window = sessionWindow(page, session.id);
  await expect(window).toBeVisible();
  const { composerTextarea: composer } = sessionWindowSelectors(window, page);
  await composer.fill("hold browser turn");
  await composer.press("Enter");
  await expect(window.getByText("browser agent ready")).toBeVisible();
  const windowId = await windowID(window);
  const connection = await connectHostedMcpClient(
    await readHostedMcpDescriptor(
      path.join(runtime.paths.homeDir, "logs", "acpmock", `${agentName}.jsonl`)
    )
  );
  const call = (tool: string, args: Record<string, unknown>) =>
    connection.client.callTool({ name: `compozy__browser_${tool}`, arguments: args });
  return {
    sessionId: session.id,
    window,
    windowId,
    composer,
    call,
    open: async (url, { reveal } = { reveal: false }) => {
      const { tab_id } = toolOutput<{ tab_id: string }>(await call("open", { url, reveal }));
      return tab_id;
    },
    close: () => teardownHostedMcp(connection, undefined),
  };
}

/** The structured output of a call that must succeed. */
export function toolOutput<T>(result: ToolResult): T {
  expect(result.isError, JSON.stringify(result.content)).toBeFalsy();
  return result.structuredContent as T;
}

/** The window of one session's Browser. */
export function sessionBrowser(page: Page, workspaceId: string, sessionId: string): Locator {
  return page.locator(
    `[data-slot="os-window-surface"][data-app="browser"][data-instance-key="${workspaceId}:session:${sessionId}"]`
  );
}

/** One page in the tab strip of a Browser window. */
export function browserStripTab(browser: Locator, tabId: string): Locator {
  return browser.locator(`[data-slot="tab-strip-tab"][data-tab-id="${tabId}"]`);
}
