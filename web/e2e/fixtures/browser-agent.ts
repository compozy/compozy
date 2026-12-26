import { createServer, type IncomingMessage, type RequestListener } from "node:http";
import { createServer as createSecureServer } from "node:https";
import path from "node:path";
import { fileURLToPath } from "node:url";

import { expect, type Locator, type Page } from "@playwright/test";

import {
  connectHostedMcpClient,
  readHostedMcpDescriptor,
  teardownHostedMcp,
  type HostedMcpConnection,
} from "./hosted-mcp";
import { sessionWindow, windowID } from "./os-navigation";
import { sessionWindowSelectors } from "./selectors";

/** The daemon of a web test or of the desktop app. */
export interface BrowserAgentRuntime {
  readonly paths?: { readonly homeDir: string };
  url(pathname: string): string;
  requestJSON<T>(pathname: string, init?: RequestInit): Promise<T>;
}

const repoRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "../../..");
const loopback = "127.0.0.1";

/** An agent whose turn does not end, so a test can call its tools. */
export const browserFixtureAgent = "browser-agent";
export const browserAgentFixturePath = path.join(
  repoRoot,
  "internal/testutil/acpmock/testdata/browser_agent_fixture.json"
);

/** Each agent has one session: its diagnostics file names the tools of the first one only. */
export function browserAgentRuntimeOptions(...agentNames: string[]) {
  return {
    chromium: true,
    seed: {
      mockAgents: agentNames.map(agentName => ({
        agentName,
        fixtureAgent: browserFixtureAgent,
        fixturePath: browserAgentFixturePath,
      })),
    },
  };
}

/** The body of a page, or a file that the site offers as a download. */
export type BrowserTestResponse = string | { file: string };

/** A promise holds the response. A function can inspect the cookies and the request. */
type BrowserTestContent =
  | BrowserTestResponse
  | Promise<BrowserTestResponse>
  | ((cookies: string, request: IncomingMessage) => BrowserTestResponse);

export interface BrowserTestSite {
  url(pathname: string): string;
  /** Gives an address its own content. */
  serve(pathname: string, content: BrowserTestContent): void;
  /** The addresses that a page asked for, in order. */
  requests(): readonly string[];
  close(): Promise<void>;
}

/**
 * Real pages for the daemon's Chromium. The title of each page is its path. A key and a certificate
 * make it an HTTPS site.
 */
export async function startBrowserTestSite(tls?: {
  key: string;
  cert: string;
}): Promise<BrowserTestSite> {
  const contents = new Map<string, BrowserTestContent>();
  const requests: string[] = [];
  const listener: RequestListener = (request, response) => {
    const pathname = request.url ?? "/";
    requests.push(pathname);
    const title = pathname.replace(/[^a-z]/g, "");
    const served = contents.get(pathname) ?? `<h1>${title}</h1>`;
    Promise.resolve(
      typeof served === "function" ? served(request.headers.cookie ?? "", request) : served
    ).then(
      content => {
        if (typeof content !== "string") {
          response.writeHead(200, {
            "content-type": "application/octet-stream",
            "content-disposition": `attachment; filename="${path.posix.basename(pathname)}"`,
          });
          response.end(content.file);
          return;
        }
        response.writeHead(200, { "content-type": "text/html; charset=utf-8" });
        response.end(`<!doctype html><title>${title}</title>${content}`);
      },
      () => response.destroy()
    );
  };
  const server = tls ? createSecureServer(tls, listener) : createServer(listener);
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
    url: pathname => `${tls ? "https" : "http"}://${loopback}:${address.port}${pathname}`,
    serve: (pathname, content) => void contents.set(pathname, content),
    requests: () => requests,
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
  runtime: BrowserAgentRuntime,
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

const pageRowHeight = 20;

/**
 * A page of one color with rows of full width. The operator sees only a picture of a page, so a
 * test finds the page by its color and a link by its row. The last row stays empty.
 */
export function browserRowPage(color: string, ...rows: string[]): string {
  const row = `display:block;box-sizing:border-box;width:100%;height:${pageRowHeight}vh;margin:0`;
  return `<style>body{margin:0;background:${color}}a,button,p{${row};font:32px/2 sans-serif;text-align:center}</style>${rows.join("")}`;
}

/**
 * Waits until the operator sees the page of this color at its final size and can use it. While an
 * agent has control, the page takes no input and keeps the size that the agent uses. With
 * `sharedDesktop`, the web client must show the whole page at the aspect ratio of the app.
 */
export async function browserPageOnScreen(
  browser: Locator,
  color: string,
  { agentControl = false, sharedDesktop = false } = {}
): Promise<Locator> {
  const canvas = browser.getByLabel("Browser page", { exact: true });
  const rgb = [1, 3, 5].map(index => Number.parseInt(color.slice(index, index + 2), 16));
  await expect
    .poll(() =>
      canvas.evaluate(
        (element, expected) => {
          if (!(element instanceof HTMLCanvasElement)) return false;
          if (element.tabIndex !== (expected.agentControl ? -1 : 0)) return false;
          const page = element.getBoundingClientRect();
          // The immediate wrapper follows the picture. The outer pane sets the requested size.
          const area = element
            .closest('[data-slot="headless-browser-surface"]')
            ?.getBoundingClientRect();
          if (!area) return false;
          if (expected.fit) {
            if (page.left < area.left - 2 || page.right > area.right + 2) return false;
            if (page.top < area.top - 2 || page.bottom > area.bottom + 2) return false;
          } else {
            // The Browser ignores clicks from a size change until it shows a picture of the new size.
            if (Math.abs(area.width - page.width) > 2) return false;
            if (Math.abs(area.height - page.height) > 2) return false;
          }
          const pixel = element.getContext("2d")?.getImageData(4, element.height - 4, 1, 1).data;
          // A frame is a JPEG image, so a color is not exact.
          return (
            pixel !== undefined &&
            expected.rgb.every((part, i) => Math.abs(part - (pixel[i] ?? 0)) < 12)
          );
        },
        { rgb, agentControl, fit: agentControl || sharedDesktop }
      )
    )
    .toBe(true);
  return canvas;
}

/** Clicks one row of a `browserRowPage` in its picture. The first row is 0. */
export async function clickBrowserRow(
  canvas: Locator,
  row: number,
  options: Omit<NonNullable<Parameters<Locator["click"]>[0]>, "position"> = {}
): Promise<void> {
  // A resize can suspend input between the first visible picture and this click.
  const page = canvas.and(canvas.page().locator('canvas[tabindex="0"]'));
  const box = await page.boundingBox();
  if (!box) throw new Error("The Browser page has no bounds.");
  const y = (box.height * (row + 0.5) * pageRowHeight) / 100;
  await page.click({ ...options, position: { x: box.width / 2, y } });
}
