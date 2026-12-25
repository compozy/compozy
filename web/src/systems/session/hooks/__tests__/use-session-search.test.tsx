// Suite: Search across the sessions of every connected computer
// Invariant: The rows of all computers join by score, a late answer to an earlier text never
//            replaces the rows of the new one, the earlier rows stay until the new answer comes,
//            and a computer without the search route gives titles and its name.
//            Earlier rows and messages stay only for the same sessions, computer, profile and text,
//            and never after a removal. Each computer says what its answer lacks, and the same id on
//            two computers is two sessions.
//            An open search finds a session that starts to match, and it keeps its rows meanwhile.
//            After a failed refresh, the rows and the note of a computer agree: its rows leave.
//            A computer with several scopes answers when all of them do.
//            The preview follows the selection when it rests and drops a late answer, and its steps
//            change the match and never the selected session. The steps go through every match of
//            the conversation, or of one author, before they go to the other end.
// Owning layer: hook (systems/session/hooks/use-session-search, use-session-search-preview)
import { onlineManager, QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, onTestFinished, vi } from "vitest";

import { DAEMON_NETWORK_POLICY } from "@/integrations/tanstack-query/daemon-network-policy";
import { computersListOptions } from "@/systems/computers/lib/query-options";
import { LOCAL_COMPUTER } from "@/systems/computers/mocks/remote-computers-fixtures";

import { SessionApiError } from "../../adapters/session-api-errors";
import { fetchSessionCatalogPage } from "../../adapters/session-catalog-api";
import { fetchSessionSearchPreview, searchSessions } from "../../adapters/session-search-api";
import { REMOTE_SESSION_REFETCH_MS } from "../../lib/session-catalog-options";
import {
  createSessionSearchReconciler,
  withdrawSessionSearches,
} from "../../lib/session-search-removal";
import { primarySessionFixture } from "../../mocks/fixtures";
import type { SearchableSession } from "../../mocks/session-search-fixtures";
import { searchFixturePreview } from "../../mocks/session-search-preview-handler";
import type {
  SessionPayload,
  SessionSearchPreviewMessage,
  SessionSearchPreviewResponse,
  SessionSearchResponse,
} from "../../types";
import { useSessionSearch, type SessionSearchScope } from "../use-session-search";
import { useSessionSearchCounts } from "../use-session-search-counts";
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

function searchHarness(remoteNames: readonly string[]) {
  const client = new QueryClient({
    defaultOptions: { queries: { ...DAEMON_NETWORK_POLICY.queries, retry: false } },
  });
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
  return { client, wrapper };
}

const everyProject = () => ({ all_workspaces: true });

function setup(
  remoteNames: readonly string[] = [],
  local: SessionSearchScope = { all_workspaces: true }
) {
  const { client, wrapper } = searchHarness(remoteNames);
  const initialProps: { text: string; scope?: SessionSearchScope } = { text: "gateway" };
  const rendered = renderHook(
    ({ text, scope = local }: typeof initialProps) =>
      useSessionSearch({ text, local: scope, remote: everyProject }),
    { initialProps, wrapper }
  );
  return { ...rendered, client };
}

async function advance(milliseconds: number) {
  await act(async () => {
    await vi.advanceTimersByTimeAsync(milliseconds);
  });
}

/** Each computer has one row with its own name. The ones in `down` fail, and `cut` has more rows. */
function answerExcept(down: ReadonlySet<string>, cut?: string) {
  search.mockImplementation(async (_request, _signal, computerId = "local") => {
    if (down.has(computerId)) throw new SessionApiError("Failed", 503);
    return response({
      query: { terms: [{ text: computerId }], filters: [] },
      messages: [messageRow(computerId, 1)],
      truncated: { sessions: false, messages: computerId === cut, targets: false },
    });
  });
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

  it("Should drop the rows of another project while the new project has no answer", async () => {
    let answerProject = (_answer: SessionSearchResponse) => {};
    search.mockImplementation(request =>
      request.workspace_id === undefined
        ? Promise.resolve(response({ messages: [messageRow("elsewhere", 1)] }))
        : new Promise(resolve => {
            answerProject = resolve;
          })
    );
    const { result, rerender } = setup();
    await waitFor(() => expect(result.current.messages).toHaveLength(1));

    rerender({ text: "gateway", scope: { workspace_id: "ws_one" } });
    expect(result.current).toMatchObject({ messages: [], pending: true, stale: false });

    await act(async () => answerProject(response({ messages: [messageRow("inside", 1)] })));
    await waitFor(() => expect(result.current.settled).toBe(true));
    expect(result.current.messages.map(row => row.session.id)).toEqual(["inside"]);
  });

  it("Should show a session that starts to match while the search stays open", async () => {
    vi.useFakeTimers();
    onTestFinished(() => {
      vi.useRealTimers();
    });
    search.mockResolvedValueOnce(response({ messages: [messageRow("earlier", 10)] }));
    const { result } = setup();
    await advance(10);
    expect(result.current.messages.map(row => row.session.id)).toEqual(["earlier"]);

    let answerAgain!: (answer: SessionSearchResponse) => void;
    search.mockReturnValueOnce(new Promise(resolve => (answerAgain = resolve)));
    await advance(REMOTE_SESSION_REFETCH_MS);
    expect(search).toHaveBeenCalledTimes(2);
    expect(result.current).toMatchObject({ pending: false, stale: false, settled: true });
    expect(result.current.messages.map(row => row.session.id)).toEqual(["earlier"]);

    await act(async () => {
      answerAgain(response({ messages: [messageRow("started", 90), messageRow("earlier", 10)] }));
      await vi.advanceTimersByTimeAsync(10);
    });
    expect(result.current.messages.map(row => row.session.id)).toEqual(["started", "earlier"]);
  });

  it("Should not send a refused text again while the search stays open", async () => {
    vi.useFakeTimers();
    onTestFinished(() => {
      vi.useRealTimers();
    });
    search.mockRejectedValue(new SessionApiError("Refused", 400));
    const { result } = setup();
    await advance(10);
    expect(result.current).toMatchObject({ refused: true, pending: false });

    await advance(REMOTE_SESSION_REFETCH_MS);
    expect(search).toHaveBeenCalledTimes(1);
  });

  it("Should forget the rows on screen after a removal and repeat the same search", async () => {
    search.mockResolvedValueOnce(response({ messages: [messageRow("rewound", 1)] }));
    const { client, result } = setup();
    await waitFor(() => expect(result.current.messages).toHaveLength(1));

    search.mockResolvedValue(response());
    act(() => withdrawSessionSearches(client));

    await waitFor(() => expect(result.current).toMatchObject({ messages: [], settled: true }));
    expect(search).toHaveBeenCalledTimes(2);
  });

  it("Should forget the retained rows when a removal comes before the new answer", async () => {
    search.mockImplementation(request =>
      request.q === "gateway"
        ? Promise.resolve(response({ messages: [messageRow("rewound", 1)] }))
        : new Promise(() => {})
    );
    const { client, result, rerender } = setup();
    await waitFor(() => expect(result.current.messages).toHaveLength(1));
    rerender({ text: "gateway time" });
    expect(result.current).toMatchObject({ stale: true, messages: [{ score: 1 }] });

    act(() => withdrawSessionSearches(client));
    await waitFor(() => expect(result.current).toMatchObject({ messages: [], pending: true }));
  });

  it("Should drop the rows of a changed session when its new read fails without a network", async () => {
    search.mockResolvedValueOnce(response({ messages: [messageRow("cleared", 1)] }));
    const { client, result } = setup();
    await waitFor(() => expect(result.current.messages).toHaveLength(1));

    onTestFinished(() => onlineManager.setOnline(true));
    onlineManager.setOnline(false);
    search.mockRejectedValue(new SessionApiError("Failed", 503));
    act(() => createSessionSearchReconciler(client).wake("cleared", "changed"));

    await waitFor(() => expect(result.current).toMatchObject({ messages: [], failed: true }));
  });

  it.each(["building", "degraded", "unavailable"] as const)(
    "Should name a linked computer whose index is %s beside a complete local answer",
    async state => {
      const index = { state, indexed_sessions: 1, total_sessions: 9 };
      search.mockImplementation(async (_request, _signal, computerId) =>
        computerId === undefined ? response() : response({ index })
      );
      const { result } = setup(["studio"]);

      await waitFor(() => expect(result.current.settled).toBe(true));
      expect(result.current.index?.state).toBe("ready");
      expect(result.current.incompleteComputers).toEqual([
        { id: "cmp_studio", name: "studio", index },
      ]);
    }
  );

  it("Should join the index states of all the profiles of a computer", async () => {
    const states = { work: "degraded", home: "ready", lab: "building" } as const;
    const scopes = (["home", "work", "lab"] as const).map(profile => ({ profile }));
    search.mockImplementation(async ({ profile }) =>
      response({
        index: {
          state: states[profile as keyof typeof states],
          indexed_sessions: 3,
          total_sessions: 4,
        },
      })
    );
    const { wrapper } = searchHarness(["studio"]);
    const { result } = renderHook(
      () => useSessionSearch({ text: "gateway", local: scopes, remote: () => scopes }),
      { wrapper }
    );

    await waitFor(() => expect(result.current.settled).toBe(true));
    const index = { state: "degraded", indexed_sessions: 9, total_sessions: 12 };
    expect(result.current.index).toEqual(index);
    expect(result.current.incompleteComputers).toEqual([
      { id: "cmp_studio", name: "studio", index },
    ]);
  });

  it("Should name a linked computer that did not answer", async () => {
    search.mockImplementation(async (_request, _signal, computerId) => {
      if (computerId !== undefined) throw new SessionApiError("Failed", 500);
      return response();
    });
    const { result } = setup(["studio"]);

    await waitFor(() => expect(result.current.settled).toBe(true));
    expect(result.current.failed).toBe(false);
    expect(result.current.incompleteComputers).toEqual([
      { id: "cmp_studio", name: "studio", index: null },
    ]);
  });

  it("Should say that this computer did not answer beside the rows of a linked one", async () => {
    search.mockImplementation(async (_request, _signal, computerId) => {
      if (computerId === undefined) throw new SessionApiError("Failed", 500);
      return response({ messages: [messageRow("studio-row", 1)] });
    });
    const { result } = setup(["studio"]);

    await waitFor(() => expect(result.current.messages).toHaveLength(1));
    expect(result.current).toMatchObject({
      failed: true,
      settled: false,
      index: { state: "unavailable" },
      incompleteComputers: [],
    });
  });

  it("Should ask only the computer that failed again on a retry", async () => {
    const down = new Set(["local"]);
    answerExcept(down);
    const { result } = setup(["studio"]);
    await waitFor(() => expect(result.current.messages).toHaveLength(1));
    expect(result.current.failed).toBe(true);

    down.clear();
    search.mockClear();
    act(() => result.current.retry());

    await waitFor(() => expect(result.current.settled).toBe(true));
    expect(result.current.failed).toBe(false);
    expect(result.current.messages).toHaveLength(2);
    expect(search).toHaveBeenCalledOnce();
    expect(search.mock.lastCall?.[2]).toBeUndefined();
  });

  it("Should name only the linked computers that failed for another reason than a refused text", async () => {
    search.mockImplementation(async (_request, _signal, computerId) => {
      throw new SessionApiError("Failed", computerId === "cmp_attic" ? 500 : 400);
    });
    const { result } = setup(["studio", "attic"]);

    await waitFor(() =>
      expect(result.current.incompleteComputers).toEqual([
        { id: "cmp_attic", name: "attic", index: null },
      ])
    );
    expect(result.current).toMatchObject({ refused: true, failed: true, settled: false });
  });

  it.each([
    {
      down: "cmp_studio",
      kept: "local",
      note: {
        failed: false,
        index: { state: "ready" },
        incompleteComputers: [{ id: "cmp_studio", name: "studio", index: null }],
      },
    },
    {
      down: "local",
      kept: "cmp_studio",
      note: { failed: true, index: { state: "unavailable" }, incompleteComputers: [] },
    },
  ])(
    "Should drop the rows of $down after a failed refresh until it answers again",
    async ({ down, kept, note }) => {
      vi.useFakeTimers();
      onTestFinished(() => {
        vi.useRealTimers();
      });
      answerExcept(new Set(), down);
      const { result } = setup(["studio"]);
      const rows = () => result.current.messages.map(row => row.session.id);
      await advance(10);
      expect(rows()).toEqual(["local", "cmp_studio"]);
      expect(result.current).toMatchObject({ failed: false, truncated: true });

      answerExcept(new Set([down]), down);
      await advance(REMOTE_SESSION_REFETCH_MS + 10);
      expect(rows()).toEqual([kept]);
      expect(result.current).toMatchObject({
        ...note,
        truncated: false,
        query: { terms: [{ text: kept }] },
      });

      answerExcept(new Set(), down);
      await advance(REMOTE_SESSION_REFETCH_MS + 10);
      expect(rows()).toEqual(["local", "cmp_studio"]);
      expect(result.current).toMatchObject({
        failed: false,
        truncated: true,
        index: { state: "ready" },
        incompleteComputers: [],
      });
    }
  );

  it("Should keep the cut of each group", async () => {
    search.mockImplementation(async (_request, _signal, computerId) =>
      response({
        truncated: {
          sessions: false,
          messages: computerId !== undefined,
          targets: computerId === undefined,
        },
      })
    );
    const { result } = setup(["studio"]);

    await waitFor(() => expect(result.current.settled).toBe(true));
    expect(result.current).toMatchObject({
      truncated: true,
      truncatedGroups: { sessions: false, messages: true, targets: true },
    });
  });
});

describe("useSessionSearchCounts", () => {
  beforeEach(() => {
    search.mockReset();
  });

  function setupCounts() {
    const { wrapper } = searchHarness(["studio"]);
    return renderHook(
      () =>
        useSessionSearchCounts({
          texts: ["gateway"],
          local: { all_workspaces: true },
          remote: everyProject,
        }),
      { wrapper }
    );
  }

  it("Should count the same id on two computers as two sessions", async () => {
    search.mockImplementation(async () =>
      response({ sessions: [titleRow("twin", 2)], messages: [messageRow("twin", 1)] })
    );
    const { result } = setupCounts();

    await waitFor(() =>
      expect(result.current.get("gateway")).toMatchObject({ count: 2, truncated: false })
    );
  });

  it.each([
    [
      "is building",
      async () =>
        response({ index: { state: "building", indexed_sessions: 1, total_sessions: 9 } }),
    ],
    ["did not answer", () => Promise.reject(new SessionApiError("Failed", 500))],
  ] as const)(
    "Should not give a complete count when a linked computer %s",
    async (_state, answer) => {
      search.mockImplementation((_request, _signal, computerId) =>
        computerId === undefined
          ? Promise.resolve(response({ messages: [messageRow("local", 1)] }))
          : answer()
      );
      const { result } = setupCounts();

      await waitFor(() =>
        expect(result.current.get("gateway")).toMatchObject({ count: 1, truncated: true })
      );
    }
  );

  it("Should count only the computers that answered the last refresh", async () => {
    vi.useFakeTimers();
    onTestFinished(() => {
      vi.useRealTimers();
    });
    answerExcept(new Set());
    const { result } = setupCounts();
    await advance(10);
    expect(result.current.get("gateway")).toMatchObject({ count: 2, truncated: false });

    answerExcept(new Set(["cmp_studio"]));
    await advance(REMOTE_SESSION_REFETCH_MS + 10);
    expect(result.current.get("gateway")).toMatchObject({ count: 1, truncated: true });

    answerExcept(new Set(["local", "cmp_studio"]));
    await advance(REMOTE_SESSION_REFETCH_MS + 10);
    expect(result.current.get("gateway")).toMatchObject({ count: null, truncated: true });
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
  /** The copy of the first session on a linked computer. */
  twin: { sessionId: "first", profile: "default", sequence: 10, computerId: "cmp_studio" },
  /** Three places in the long conversation. */
  start: { sessionId: "long", profile: "default", sequence: 10 },
  middle: { sessionId: "long", profile: "default", sequence: 490 },
  end: { sessionId: "long", profile: "default", sequence: 1_200 },
} as const;

/** 120 matches at 10, 20 and so on. The operator and the agent take turns, the operator first. */
const LONG_CONVERSATION: readonly SearchableSession[] = [
  {
    session: session("long", "Long"),
    messages: Array.from({ length: 120 }, (_, index) => ({
      sequence: (index + 1) * 10,
      author: index % 2 === 0 ? ("operator" as const) : ("agent" as const),
      at: "2026-12-20T12:00:00Z",
      text: `The gateway stops ${index}`,
    })),
  },
];

/** Answers as the daemon does, with at most 50 matches around the message. */
function readLongConversation() {
  readPreview.mockImplementation(async request =>
    searchFixturePreview(LONG_CONVERSATION, {
      sessionId: request.session_id,
      sequence: request.sequence ?? null,
      text: request.q ?? "",
      from: request.from,
    })
  );
}

interface PreviewProps {
  selected: keyof typeof PREVIEW_TARGETS;
  words?: string;
  from?: ("me" | "agent")[];
}

function setupPreview(props: Partial<PreviewProps> = {}) {
  const client = new QueryClient({
    defaultOptions: { queries: { ...DAEMON_NETWORK_POLICY.queries, retry: false } },
  });
  const wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={client}>{children}</QueryClientProvider>
  );
  const initialProps: PreviewProps = { selected: "first", ...props };
  const rendered = renderHook(
    ({ selected, words = "gateway", from = [] }: PreviewProps) =>
      useSessionSearchPreview({
        selected,
        targetOf: value => PREVIEW_TARGETS[value as keyof typeof PREVIEW_TARGETS],
        words,
        from,
      }),
    { initialProps, wrapper }
  );
  return { ...rendered, client };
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

  it("Should read the conversation without a network", async () => {
    onTestFinished(() => onlineManager.setOnline(true));
    onlineManager.setOnline(false);
    readPreview.mockImplementation(async request => conversation(request.session_id, [10], 10));
    const { result } = setupPreview();

    await waitFor(() => expect(result.current?.status).toBe("ready"));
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

  it("Should reach the matches behind the first 50 and keep the count during each step", async () => {
    readLongConversation();
    const { result } = setupPreview({ selected: "middle" });
    await waitFor(() => expect(result.current?.status).toBe("ready"));
    expect(result.current).toMatchObject({ position: 49, matchCount: 120, first: false });

    // The first answer has the matches 24 to 73, so these steps need no other one.
    for (let position = 50; position <= 73; position += 1) {
      act(() => result.current?.next?.());
      expect(result.current).toMatchObject({ status: "ready", position, matchCount: 120 });
    }
    await waitFor(() =>
      expect(result.current?.messages.find(message => message.selected)?.sequence).toBe(730)
    );
    act(() => result.current?.next?.());
    expect(result.current).toMatchObject({ sequence: 740, position: 74, matchCount: 120 });
  });

  it("Should go to the other end only from the real last and first match", async () => {
    readLongConversation();
    const { result } = setupPreview({ selected: "end" });
    await waitFor(() => expect(result.current?.position).toBe(120));

    act(() => result.current?.next?.());
    // The preview stays at the last match until the first ones come.
    expect(result.current).toMatchObject({ status: "ready", position: 120, matchCount: 120 });
    await waitFor(() => expect(result.current?.position).toBe(1));
    expect(result.current).toMatchObject({ sequence: 10, first: true, matchCount: 120 });

    act(() => result.current?.previous?.());
    await waitFor(() => expect(result.current?.position).toBe(120));
    act(() => result.current?.previous?.());
    expect(result.current).toMatchObject({ sequence: 1_190, position: 119, matchCount: 120 });
  });

  it.each([
    { end: "first", selected: "end", step: "next", from: 120, to: 1 },
    { end: "last", selected: "start", step: "previous", from: 1, to: 120 },
  ] as const)(
    "Should keep the match when the read of the $end match fails, and read it again on the next step",
    async ({ selected, step, from, to }) => {
      readLongConversation();
      const { client, result } = setupPreview({ selected });
      await waitFor(() => expect(result.current?.position).toBe(from));

      readPreview.mockRejectedValueOnce(new SessionApiError("Failed", 503));
      act(() => result.current?.[step]?.());
      await waitFor(() => expect(readPreview).toHaveBeenCalledTimes(2));
      await waitFor(() => expect(client.isFetching()).toBe(0));
      // The failure reaches the hook in a later task.
      await act(async () => {
        await new Promise(resolve => setTimeout(resolve, 0));
      });
      expect(result.current).toMatchObject({ status: "ready", position: from, matchCount: 120 });

      act(() => result.current?.[step]?.());
      await waitFor(() => expect(result.current?.position).toBe(to));
    }
  );

  it("Should count and step only the matches of one author", async () => {
    readLongConversation();
    const { result } = setupPreview({ selected: "start", from: ["me"] });
    await waitFor(() => expect(result.current?.status).toBe("ready"));
    expect(result.current).toMatchObject({ position: 1, matchCount: 60 });

    act(() => result.current?.next?.());
    expect(result.current).toMatchObject({ sequence: 30, position: 2, matchCount: 60 });
    act(() => result.current?.previous?.());
    act(() => result.current?.previous?.());
    await waitFor(() => expect(result.current?.position).toBe(60));
    expect(result.current?.sequence).toBe(1_190);
    for (const [request] of readPreview.mock.calls) expect(request.from).toEqual(["me"]);
  });

  it("Should keep the matches of other authors out of a search with two authors", async () => {
    const authors = ["operator", "agent", "automation"] as const;
    const said = authors.map((author, index) => ({
      sequence: (index + 1) * 10,
      author,
      at: "2026-12-20T12:00:00Z",
      text: "The gateway stops",
    }));
    readPreview.mockImplementation(async request =>
      searchFixturePreview([{ session: session("first", "First"), messages: said }], {
        sessionId: request.session_id,
        sequence: request.sequence ?? null,
        text: request.q ?? "",
        from: request.from,
      })
    );
    const { result } = setupPreview({ from: ["me", "agent"] });
    await waitFor(() => expect(result.current?.status).toBe("ready"));
    expect(result.current).toMatchObject({ position: 1, matchCount: 2 });

    act(() => result.current?.previous?.());
    await waitFor(() => expect(result.current?.sequence).toBe(20));
  });

  it("Should keep the count and the steps when the read of one step fails", async () => {
    readPreview.mockImplementation(async request => {
      if (request.sequence === 20) throw new SessionApiError("Failed", 500);
      return conversation(request.session_id, [10, 20, 30], request.sequence);
    });
    const { result } = setupPreview();
    await waitFor(() => expect(result.current?.status).toBe("ready"));

    act(() => result.current?.next?.());
    await waitFor(() => expect(result.current?.status).toBe("unavailable"));
    expect(result.current).toMatchObject({ position: 2, matchCount: 3 });
    act(() => result.current?.next?.());
    await waitFor(() => expect(result.current?.status).toBe("ready"));
    expect(result.current?.position).toBe(3);
  });

  it.each([
    ["the copy of the session on another computer", { selected: "twin" }],
    ["another text", { selected: "first", words: "timeout" }],
  ] as const)("Should not show the earlier messages for %s", async (_change, props) => {
    readPreview.mockImplementation((request, _signal, computerId) =>
      computerId === undefined && request.q === "gateway"
        ? Promise.resolve(conversation(request.session_id, [10, 20], request.sequence))
        : new Promise(() => {})
    );
    const { result, rerender } = setupPreview();
    await waitFor(() => expect(result.current?.status).toBe("ready"));

    rerender(props);
    await waitFor(() => expect(result.current).toMatchObject({ status: "loading", messages: [] }));
    expect(result.current?.value).toBe(props.selected);
  });

  it("Should forget the messages on screen after a removal, also during a step", async () => {
    let removed = false;
    readPreview.mockImplementation(request => {
      if (removed) {
        return Promise.reject(
          new SessionApiError("Gone", 409, "first", { code: "session_search_match_gone" })
        );
      }
      return request.sequence === 20
        ? new Promise(() => {})
        : Promise.resolve(conversation(request.session_id, [10, 20], request.sequence));
    });
    const { client, result } = setupPreview();
    await waitFor(() => expect(result.current?.status).toBe("ready"));
    act(() => result.current?.next?.());
    expect(result.current).toMatchObject({ status: "ready", sequence: 20 });

    removed = true;
    act(() => withdrawSessionSearches(client));
    await waitFor(() => expect(result.current).toMatchObject({ status: "gone", messages: [] }));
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
