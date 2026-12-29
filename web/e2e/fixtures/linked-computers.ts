import type { Page, Route } from "@playwright/test";

import type { AgentInstancePayload, AgentInstancesResponse } from "@/systems/agent/types";
import type { ComputerListResponse, ComputerPayload } from "@/systems/computers/types";
import type {
  SessionCatalogPageResponse,
  SessionMessageItem,
  SessionPayload,
} from "@/systems/session/types";

import type { BrowserRuntime } from "./runtime";

const PAGE_ROWS = 100;

/** One computer that this page gets from the test. The daemon does not know it. */
export interface LinkedComputer {
  computer: ComputerPayload;
  sessions: readonly SessionPayload[];
  /** The messages that this computer received. A function gives them a new time in each read. */
  messages: () => readonly SessionMessageItem[];
  agents?: readonly AgentInstancePayload[];
}

export function linkedComputer(
  overrides: Pick<ComputerPayload, "id" | "name"> & Partial<ComputerPayload>
): ComputerPayload {
  return {
    account_id: "acct_e2e",
    platform: "darwin_arm64",
    version: "0.8.0",
    protocol: { min: 1, max: 1 },
    status: "connected",
    enabled: true,
    plan_state: "ok",
    load_balancing_weight: 50,
    routes: [],
    route_in_use: null,
    scopes: ["sessions:operate", "settings:write"],
    diagnosis: null,
    added_at: "2026-12-01T09:00:00Z",
    last_connected_at: "2026-12-28T09:00:00Z",
    ...overrides,
  };
}

/** One page of the session catalog, with the columns that the read asks for. */
export function catalogPage(
  query: URLSearchParams,
  rows: readonly SessionPayload[]
): SessionCatalogPageResponse {
  const columns = new Set(query.getAll("board_column"));
  const found =
    columns.size === 0 ? rows : rows.filter(({ board_column: column }) => columns.has(column));
  const start = Number(query.get("cursor") ?? 0);
  const end = Math.min(found.length, start + Number(query.get("limit") ?? PAGE_ROWS));
  const hasMore = end < found.length;
  return {
    sessions: found.slice(start, end),
    ancestors: [],
    page: {
      limit: PAGE_ROWS,
      has_more: hasMore,
      total: found.length,
      ...(hasMore ? { next_cursor: String(end) } : {}),
    },
  };
}

async function answered<T>(route: Route): Promise<T> {
  const response = await route.fetch();
  return (await response.json()) as T;
}

/**
 * Adds linked computers in front of the daemon. This page gets their sessions, their messages,
 * their agents and silent event streams from here. Each other read of them gets the answer of this
 * daemon. `here` changes what the page reads about this computer.
 */
export async function serveLinkedComputers(
  page: Page,
  runtime: BrowserRuntime,
  linked: readonly LinkedComputer[],
  here: Partial<ComputerListResponse["local"]> = {}
): Promise<void> {
  const byId = new Map(linked.map(item => [item.computer.id, item]));
  const linkedPath = (url: URL) => {
    const [, id = "", path = ""] = /^\/c\/([^/]+)(\/.*)$/u.exec(url.pathname) ?? [];
    const item = byId.get(id);
    return item ? { item, path } : null;
  };
  // The web reads the linked computers only for a signed-in account.
  await page.route(
    url => url.pathname === "/api/account",
    async route => {
      if (route.request().method() !== "GET") return route.fallback();
      const account = await answered<Record<string, unknown>>(route);
      return route.fulfill({ json: { ...account, signed_in: true } });
    }
  );
  await page.route(
    url => url.pathname === "/api/computers",
    async route => {
      if (route.request().method() !== "GET") return route.fallback();
      const { local } = await answered<ComputerListResponse>(route);
      const list: ComputerListResponse = {
        local: { ...local, ...here },
        computers: linked.map(({ computer }) => computer),
      };
      return route.fulfill({ json: list });
    }
  );
  // An open stream without events, so the page does not poll.
  await page.routeWebSocket(
    url => linkedPath(url) !== null,
    () => {}
  );
  await page.route(
    url => linkedPath(url) !== null,
    async route => {
      const url = new URL(route.request().url());
      const { item, path } = linkedPath(url)!;
      switch (path) {
        case "/api/sessions":
          return route.fulfill({ json: catalogPage(url.searchParams, item.sessions) });
        case "/api/sessions/messages":
          return route.fulfill({ json: { messages: item.messages(), next_cursor: "" } });
        case "/api/agent-instances": {
          const instances = [...(item.agents ?? [])];
          const list: AgentInstancesResponse = {
            instances,
            active_count: instances.length,
            max_active_instances: 10,
            next_cursor: "",
          };
          return route.fulfill({ json: list });
        }
        default:
          return route.fulfill({
            response: await route.fetch({ url: runtime.url(path + url.search) }),
          });
      }
    }
  );
}
