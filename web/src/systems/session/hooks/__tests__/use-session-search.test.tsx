// Suite: Search across the sessions of every connected computer
// Invariant: The rows of all computers join by score, a late answer to an earlier text never
//            replaces the rows of the new one, the earlier rows stay until the new answer comes,
//            and a computer without the search route gives titles and its name.
//            A computer with several scopes answers when all of them do.
//            The preview follows the selection when it rests and drops a late answer, and its steps
//            change the match and never the selected session.
// Owning layer: hook (systems/session/hooks/use-session-search, use-session-search-preview)
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { computersListOptions } from "@/systems/computers/lib/query-options";
import { LOCAL_COMPUTER } from "@/systems/computers/mocks/remote-computers-fixtures";

import { SessionApiError } from "../../adapters/session-api-errors";
import { fetchSessionCatalogPage } from "../../adapters/session-catalog-api";
import { fetchSessionSearchPreview, searchSessions } from "../../adapters/session-search-api";
import { primarySessionFixture } from "../../mocks/fixtures";
import type {
  SessionPayload,
  SessionSearchPreviewMessage,
  SessionSearchPreviewResponse,
  SessionSearchResponse,
} from "../../types";
import { useSessionSearch, type SessionSearchScope } from "../use-session-search";
import { useSessionSearchPreview } from "../use-session-search-preview";

vi.mock("../../adapters/session-search-api", () => ({
  fetchSessionSearchPreview: vi.fn(),
  searchSessions: vi.fn(),
}));
vi.mock("../../adapters/session-catalog-api", () => ({
  fetchSessionCatalogPage: vi.fn(),
  fetchSessionFacets: vi.fn(),
}));

const search = vi.mocked(searchSessions);
const readPreview = vi.mocked(fetchSessionSearchPreview);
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

function previewMessage(sequence: number, selected: boolean): SessionSearchPreviewMessage {
  return {
    sequence,
    author: "agent",
    at: "2026-12-20T12:00:00Z",
    selected,
    segments: [{ text: "gateway", hit: true }, { text: ` ${sequence}` }],
  };
}

/** A conversation with one match for each sequence, around the one that the request names. */
function conversation(
  sessionId: string,
  matches: readonly number[],
  at?: number
): SessionSearchPreviewResponse {
  return {
    session_id: sessionId,
    messages: matches.map(sequence => previewMessage(sequence, sequence === at)),
    matches: matches.map(sequence => previewMessage(sequence, sequence === at)),
    match_offset: 0,
    match_count: matches.length,
  };
}

const PREVIEW_TARGETS = {
  first: { sessionId: "first", profile: "default", sequence: 10 },
  passed: { sessionId: "passed", profile: "default", sequence: 1 },
  studio: { sessionId: "studio", profile: "work", sequence: 5, computerId: "cmp_studio" },
} as const;

function setupPreview() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={client}>{children}</QueryClientProvider>
  );
  return renderHook(
    ({ selected }: { selected: keyof typeof PREVIEW_TARGETS }) =>
      useSessionSearchPreview({
        selected,
        targetOf: value => PREVIEW_TARGETS[value as keyof typeof PREVIEW_TARGETS],
        words: "gateway",
        authors: null,
      }),
    { initialProps: { selected: "first" as keyof typeof PREVIEW_TARGETS }, wrapper }
  );
}

describe("useSessionSearchPreview", () => {
  beforeEach(() => {
    readPreview.mockReset();
  });

  it("Should follow the selection when it rests and drop a late answer [UT-015]", async () => {
    const waiting = new Map<string, (answer: SessionSearchPreviewResponse) => void>();
    readPreview.mockImplementation(
      request => new Promise(resolve => waiting.set(request.session_id, resolve))
    );
    const { result, rerender } = setupPreview();
    expect(result.current).toMatchObject({ value: "first", status: "loading" });

    // The arrows pass over one row on the way to the next one.
    rerender({ selected: "passed" });
    rerender({ selected: "studio" });
    await waitFor(() => expect(result.current?.value).toBe("studio"));
    expect(readPreview).toHaveBeenLastCalledWith(
      { session_id: "studio", profile: "work", q: "gateway", sequence: 5 },
      expect.any(AbortSignal),
      "cmp_studio"
    );
    expect(waiting.has("passed")).toBe(false);

    await act(async () => waiting.get("studio")?.(conversation("studio", [5], 5)));
    await waitFor(() => expect(result.current?.status).toBe("ready"));
    await act(async () => waiting.get("first")?.(conversation("first", [10, 20], 10)));

    expect(result.current).toMatchObject({ value: "studio", sequence: 5, matchCount: 1 });
    expect(result.current?.messages.map(message => message.sequence)).toEqual([5]);
  });

  it("Should step through the matches and stay on the selected session [UT-015]", async () => {
    readPreview.mockImplementation(async request =>
      conversation(request.session_id, [10, 20, 30], request.sequence)
    );
    const { result } = setupPreview();
    await waitFor(() => expect(result.current?.status).toBe("ready"));
    expect(result.current).toMatchObject({ position: 1, matchCount: 3, first: true });

    act(() => result.current?.next?.());
    expect(result.current).toMatchObject({ value: "first", sequence: 20, position: 2 });
    expect(result.current?.status).toBe("ready");
    await waitFor(() =>
      expect(result.current?.messages.find(message => message.selected)?.sequence).toBe(20)
    );

    act(() => result.current?.previous?.());
    expect(result.current).toMatchObject({ value: "first", sequence: 10, first: true });
    act(() => result.current?.previous?.());
    expect(result.current).toMatchObject({ value: "first", sequence: 30, position: 3 });
    act(() => result.current?.next?.());
    expect(result.current).toMatchObject({ value: "first", sequence: 10, position: 1 });
    expect(new Set(readPreview.mock.calls.map(([request]) => request.session_id))).toEqual(
      new Set(["first"])
    );
  });

  it("Should say that the message is gone only for that answer of the daemon", async () => {
    readPreview.mockRejectedValue(
      new SessionApiError("Gone", 409, "first", { code: "session_search_match_gone" })
    );
    const gone = setupPreview();
    await waitFor(() => expect(gone.result.current?.status).toBe("gone"));

    readPreview.mockRejectedValue(new SessionApiError("Failed", 500));
    const failed = setupPreview();
    await waitFor(() => expect(failed.result.current?.status).toBe("unavailable"));
  });
});
