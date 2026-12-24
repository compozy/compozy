// Suite: Search across the sessions of every connected computer
// Invariant: The rows of all computers join by score, a late answer to an earlier text never
//            replaces the rows of the new one, the earlier rows stay until the new answer comes,
//            and a computer without the search route gives titles and its name.
//            A computer with several scopes answers when all of them do.
// Owning layer: hook (systems/session/hooks/use-session-search)
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { computersListOptions } from "@/systems/computers/lib/query-options";
import { LOCAL_COMPUTER } from "@/systems/computers/mocks/remote-computers-fixtures";

import { SessionApiError } from "../../adapters/session-api-errors";
import { fetchSessionCatalogPage } from "../../adapters/session-catalog-api";
import { searchSessions } from "../../adapters/session-search-api";
import { primarySessionFixture } from "../../mocks/fixtures";
import type { SessionPayload, SessionSearchResponse } from "../../types";
import { useSessionSearch, type SessionSearchScope } from "../use-session-search";

vi.mock("../../adapters/session-search-api", () => ({ searchSessions: vi.fn() }));
vi.mock("../../adapters/session-catalog-api", () => ({
  fetchSessionCatalogPage: vi.fn(),
  fetchSessionFacets: vi.fn(),
}));

const search = vi.mocked(searchSessions);
const catalogPage = vi.mocked(fetchSessionCatalogPage);

function session(id: string, name: string): SessionPayload {
  return { ...primarySessionFixture, id, name, updated_at: "2026-12-20T12:00:00Z" };
}

function response(overrides: Partial<SessionSearchResponse> = {}): SessionSearchResponse {
  return {
    index: { state: "ready", indexed_sessions: 4, total_sessions: 4 },
    query: { terms: [{ text: "gateway" }], filters: [] },
    sessions: [],
    messages: [],
    targets: [],
    truncated: { sessions: false, messages: false, targets: false },
    ...overrides,
  };
}

function titleRow(id: string, score: number): SessionSearchResponse["sessions"][number] {
  return { session: session(id, id), title_segments: [{ text: id }], match_count: 0, score };
}

function messageRow(id: string, score: number): SessionSearchResponse["messages"][number] {
  return {
    session: session(id, id),
    match: {
      session_id: id,
      sequence: 7,
      author: "operator",
      at: "2026-12-20T12:00:00Z",
      snippet: "The gateway stops",
      segments: [{ text: "The " }, { text: "gateway", hit: true }, { text: " stops" }],
    },
    match_count: 1,
    score,
  };
}

function setup(
  remoteNames: readonly string[] = [],
  local: SessionSearchScope = { all_workspaces: true }
) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  client.setQueryData(computersListOptions(true).queryKey, {
    computers: remoteNames.map(name => ({
      id: `cmp_${name}`,
      name,
      platform: "darwin_arm64",
      version: "1.0.0",
      status: "connected",
      enabled: true,
      scopes: ["sessions:operate", "settings:write"],
      diagnosis: null,
      account_id: "acct_1",
      added_at: "2026-12-15T00:00:00Z",
      last_connected_at: "2026-12-15T10:00:00Z",
      load_balancing_weight: 1,
      plan_state: "ok",
      protocol: { min: 1, max: 1 },
      route_in_use: null,
      routes: [],
    })),
    local: LOCAL_COMPUTER,
  } as never);
  const wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={client}>{children}</QueryClientProvider>
  );
  return renderHook(
    ({ text }: { text: string }) =>
      useSessionSearch({
        text,
        local,
        remote: () => ({ all_workspaces: true }),
      }),
    { initialProps: { text: "gateway" }, wrapper }
  );
}

describe("useSessionSearch", () => {
  beforeEach(() => {
    search.mockReset();
    catalogPage.mockReset();
  });

  it("Should join the rows of several computers by score and name the computer of each", async () => {
    search.mockImplementation(async (_request, _signal, computerId) =>
      computerId === undefined
        ? response({
            sessions: [titleRow("local-title", 1_000)],
            messages: [messageRow("local-best", 90), messageRow("local-last", 10)],
          })
        : response({
            sessions: [titleRow("studio-title", 2_000)],
            messages: [messageRow("studio-middle", 40)],
          })
    );
    const { result } = setup(["studio"]);

    await waitFor(() => expect(result.current.settled).toBe(true));

    expect(result.current.sessions.map(row => row.session.id)).toEqual([
      "studio-title",
      "local-title",
    ]);
    expect(result.current.messages.map(row => row.session.id)).toEqual([
      "local-best",
      "studio-middle",
      "local-last",
    ]);
    expect(result.current.messages.map(row => row.computer?.name)).toEqual([
      undefined,
      "studio",
      undefined,
    ]);
  });

  it("Should keep the earlier rows until the new answer comes and drop a late one", async () => {
    const waiting = new Map<string, (answer: SessionSearchResponse) => void>();
    search.mockImplementation(
      request => new Promise(resolve => waiting.set(request.q, answer => resolve(answer)))
    );
    const { result, rerender } = setup();
    expect(result.current.pending).toBe(true);

    await act(async () => waiting.get("gateway")?.(response({ messages: [messageRow("a", 1)] })));
    await waitFor(() => expect(result.current.messages[0]?.session.id).toBe("a"));

    rerender({ text: "gateway time" });
    expect(result.current.messages[0]?.session.id).toBe("a");
    expect(result.current).toMatchObject({ stale: true, settled: false, pending: false });

    rerender({ text: "gateway timeout" });
    await act(async () =>
      waiting.get("gateway timeout")?.(response({ messages: [messageRow("c", 1)] }))
    );
    await waitFor(() => expect(result.current.messages[0]?.session.id).toBe("c"));

    await act(async () =>
      waiting.get("gateway time")?.(response({ messages: [messageRow("b", 1)] }))
    );
    expect(result.current.messages.map(row => row.session.id)).toEqual(["c"]);
    expect(result.current).toMatchObject({ stale: false, settled: true });
  });

  it("Should give the titles of an older computer and its name", async () => {
    search.mockImplementation(async (_request, _signal, computerId) => {
      if (computerId !== undefined) throw new SessionApiError("Not found", 404);
      return response({ messages: [messageRow("local", 5)] });
    });
    catalogPage.mockResolvedValue({
      sessions: [session("old-1", "Gateway timeout")],
      page: { has_more: false, limit: 50, total: 1 },
    } as never);
    const { result } = setup(["old-studio"]);

    await waitFor(() => expect(result.current.settled).toBe(true));

    expect(result.current.olderComputers).toEqual(["old-studio"]);
    expect(result.current.index?.state).toBe("ready");
    expect(result.current.sessions).toMatchObject([
      {
        session: { id: "old-1", computerId: "cmp_old-studio" },
        title_segments: [{ text: "Gateway", hit: true }, { text: " timeout" }],
      },
    ]);
    expect(result.current.messages.map(row => row.session.id)).toEqual(["local"]);
  });

  it("Should wait for every scope of this computer and join their rows by score", async () => {
    const waiting = new Map<string, (answer: SessionSearchResponse) => void>();
    search.mockImplementation(
      request =>
        new Promise(resolve => waiting.set(request.profile ?? "", answer => resolve(answer)))
    );
    const { result } = setup(
      [],
      [
        { all_workspaces: true, profile: "default", label: ["lbl_default"] },
        { all_workspaces: true, profile: "work", label: ["lbl_work"] },
      ]
    );

    await act(async () => waiting.get("default")?.(response({ messages: [messageRow("low", 1)] })));
    expect(result.current).toMatchObject({ messages: [], pending: true, settled: false });

    await act(async () => waiting.get("work")?.(response({ messages: [messageRow("high", 9)] })));
    await waitFor(() => expect(result.current.settled).toBe(true));
    expect(result.current.messages.map(row => row.session.id)).toEqual(["high", "low"]);
  });
});
