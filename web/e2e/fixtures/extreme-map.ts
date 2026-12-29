import type { Page, Route } from "@playwright/test";

import type { ComputerListResponse } from "@/systems/computers/types";
import type {
  SessionCatalogPageResponse,
  SessionMessageItem,
  SessionPayload,
} from "@/systems/session/types";

import type { BrowserRuntime } from "./runtime";

/**
 * The size of the `extreme` scenario of the map prototype: 420 sessions on ten computers. This
 * computer has one real session, and it gives the shape of the others.
 */
const REMOTE_SESSIONS = [90, 70, 65, 55, 50, 45, 30, 13, 1] as const;
export const EXTREME_COMPUTERS = REMOTE_SESSIONS.length + 1;
export const EXTREME_SESSIONS = REMOTE_SESSIONS.reduce((sum, count) => sum + count, 1);

const FAMILY = 8;
const MESSAGES_PER_COMPUTER = 3;
const PAGE_ROWS = 100;
const DEVICES = ["mac-studio", "macbook", "pc-tower", "mac-mini", "server", "cloud"] as const;

const computerIdOf = (index: number) => `cmp_perf_${index}`;
const sessionIdOf = (computer: number, index: number) => `sess-perf-${computer}-${index}`;

function stateOf(index: number): Pick<SessionPayload, "badge" | "board_column"> {
  if (index % 45 === 7) return { badge: "needs-attention", board_column: "needs_you" };
  if (index % 3 === 2) return { badge: "done", board_column: "done" };
  if (index % 5 === 4) return { badge: "waiting", board_column: "waiting" };
  return { badge: "running", board_column: "working" };
}

function sessionsOf(computer: number, count: number, template: SessionPayload): SessionPayload[] {
  return Array.from({ length: count }, (_, index) => {
    const lead = index - (index % FAMILY);
    const startedAt = new Date(Date.now() - (count - index) * 60_000).toISOString();
    return {
      ...template,
      id: sessionIdOf(computer, index),
      name: `Task ${index + 1} of computer ${computer + 1}`,
      ...stateOf(index),
      lineage: null,
      tree_parent_session_id: index === lead ? undefined : sessionIdOf(computer, lead),
      pending_interactions: [],
      created_at: startedAt,
      updated_at: startedAt,
    };
  });
}

/** Messages from the leaders of the computer before this one. */
function messagesOf(computer: number, template: SessionPayload): SessionMessageItem[] {
  const sender = (computer + REMOTE_SESSIONS.length - 1) % REMOTE_SESSIONS.length;
  const pairs = Math.min(REMOTE_SESSIONS[computer]!, REMOTE_SESSIONS[sender]!) / FAMILY;
  const count = Math.min(MESSAGES_PER_COMPUTER, Math.floor(pairs));
  return Array.from({ length: count }, (_, index) => ({
    id: `rcpt_${String(computer * 100 + index).padStart(32, "0")}`,
    kind: "message" as const,
    created_at: new Date().toISOString(),
    from: {
      kind: "computer",
      computer_id: computerIdOf(sender),
      session_id: sessionIdOf(sender, index * FAMILY),
    },
    to: {
      session_id: sessionIdOf(computer, index * FAMILY),
      workspace_id: template.workspace_id ?? "",
    },
  }));
}

function pageOf(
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

async function computersWith(route: Route): Promise<ComputerListResponse> {
  const response = await route.fetch();
  const list = (await response.json()) as ComputerListResponse;
  const computers = REMOTE_SESSIONS.map((_, index): ComputerListResponse["computers"][number] => ({
    id: computerIdOf(index),
    account_id: "acct_perf",
    name: `Computer ${index + 1}`,
    platform: "darwin_arm64",
    device_kind: DEVICES[index % DEVICES.length],
    version: "0.8.0",
    protocol: { min: 1, max: 1 },
    status: "connected",
    enabled: true,
    plan_state: "ok",
    load_balancing_weight: 50,
    routes: [],
    route_in_use: null,
    scopes: ["sessions:operate"],
    diagnosis: null,
    added_at: "2026-12-01T09:00:00Z",
    last_connected_at: "2026-12-28T09:00:00Z",
  }));
  return { ...list, computers };
}

/**
 * Adds nine linked computers in front of the daemon. This page gets their sessions, their messages
 * and silent event streams from here. Each other read of them gets the answer of this daemon.
 */
export async function serveExtremeMap(
  page: Page,
  runtime: BrowserRuntime,
  template: SessionPayload
): Promise<void> {
  const rows = REMOTE_SESSIONS.map((count, index) => sessionsOf(index, count, template));
  await page.route(
    url => url.pathname === "/api/computers",
    async route => route.fulfill({ json: await computersWith(route) })
  );
  // An open stream without events: the page then does not poll during the measurement.
  await page.routeWebSocket(
    url => url.pathname.startsWith("/c/cmp_perf_"),
    () => {}
  );
  await page.route(
    url => url.pathname.startsWith("/c/cmp_perf_"),
    async route => {
      const url = new URL(route.request().url());
      const [, id = "", path = ""] = /^\/c\/cmp_perf_(\d+)(\/.*)$/u.exec(url.pathname) ?? [];
      const computer = Number(id);
      switch (path) {
        case "/api/sessions":
          return route.fulfill({ json: pageOf(url.searchParams, rows[computer] ?? []) });
        case "/api/sessions/messages":
          return route.fulfill({
            json: { messages: messagesOf(computer, template), next_cursor: "" },
          });
        default:
          return route.fulfill({
            response: await route.fetch({ url: runtime.url(path + url.search) }),
          });
      }
    }
  );
}
