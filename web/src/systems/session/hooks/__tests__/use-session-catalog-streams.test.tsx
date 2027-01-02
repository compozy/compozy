import { agentKeys } from "@/systems/agent/lib/query-keys";
import { agentInstanceFixture } from "@/systems/agent/mocks";
import { notificationKeys } from "@/systems/notifications";
import {
  type InferDataFromTag,
  InfiniteQueryObserver,
  QueryClient,
  QueryClientProvider,
  QueryObserver,
  useInfiniteQuery,
  useQuery,
} from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, type MockInstance, vi } from "vitest";

import { ComputerScopeContext } from "@/lib/computer-scope-context";
import { statusKeys } from "@/systems/status";
import { createDeferred } from "@/test/event-recorder";
import { computerRegistryKeys } from "@/systems/computers/lib/query-keys";
import { DEFAULT_COMPUTERS_LIST } from "@/systems/computers/mocks/handlers";
import type { ComputerPayload } from "@/systems/computers/types";
import { resetProfileViews, setProfileView } from "@/systems/profiles";
import { runtimeIdentityOptions } from "@/systems/status";
import { runtimeIdentityFixture } from "@/systems/status/mocks/fixtures";
import { USER_SCOPE_SELECTOR } from "@/systems/workspace";

import { primarySessionFixture } from "../../mocks/fixtures";
import { filesKeys } from "@/systems/files";

import { credentialKeysFor } from "@/systems/credentials/lib/query-keys";
import { nativeAppKeys } from "@/systems/native-apps/lib/query-keys";
import { NATIVE_APP_STATUS_WAKE_MS } from "@/systems/native-apps/lib/status-reconciler";

import { sessionKeys } from "../../lib/query-keys";
import { sessionCatalogAllPagesOptions } from "../../lib/session-catalog-all-pages";
import { sessionCatalogOptions } from "../../lib/session-catalog-options";
import { sessionChangesKeys } from "../../lib/session-changes-query";
import { CREDENTIAL_REQUESTS_WAKE_MS } from "../../lib/session-credential-reconciler";
import { sessionMessagesOptions } from "../../lib/session-messages-options";
import { SIDE_CHAT_REREAD_MS } from "../../lib/session-side-reconciler";
import { sessionRightRegionStore } from "@/systems/session-panels/right-region";
import {
  requestSessionReviewChanges,
  useSessionReviewPanelState,
} from "../use-session-review-panel-state";
import {
  sessionDetailOptions,
  sessionExpiredInteractionsOptions,
  sessionRelayedInteractionsOptions,
  sessionTranscriptOptions,
} from "../../lib/query-options";
import type { SessionTranscriptData } from "../../lib/session-transcript-query";
import type { fetchSessionFacets } from "../../adapters/session-catalog-api";
import type {
  NormalizedSessionTranscriptResponse,
  SessionMessage,
  SessionPayload,
  SessionState,
} from "../../types";
import {
  useSessionCatalogStreamLive,
  useSessionCatalogStreams,
  type SessionCatalogEventSource,
} from "../use-session-catalog-streams";
import { useSessionCredentials } from "../use-session-credentials";
import { createCatalogReconciler } from "../session-catalog-reconciliation";
import { sessionCatalogStreamsLogic } from "../session-catalog-streams-store";
import {
  SESSION_BOARD_PAGE_SIZE,
  sessionBoardPageOptions,
  sessionCatalogPageQueryOptions,
  sessionFacetsOptions,
} from "../../lib/session-catalog-options";

vi.mock("../../adapters/session-catalog-api", async importOriginal => ({
  ...(await importOriginal<typeof import("../../adapters/session-catalog-api")>()),
  fetchSessionRows: vi.fn(),
}));

import { fetchSessionRows } from "../../adapters/session-catalog-api";

vi.mock("../../adapters/session-api", async importOriginal => ({
  ...(await importOriginal<typeof import("../../adapters/session-api")>()),
  fetchSession: vi.fn(),
  fetchSessionInteractions: vi.fn(),
  fetchSessionPendingWithDescendants: vi.fn(),
  fetchSessionTranscript: vi.fn(),
}));

import {
  fetchSession,
  fetchSessionInteractions,
  fetchSessionPendingWithDescendants,
  fetchSessionTranscript,
} from "../../adapters/session-api";

const WORKSPACE_ID = primarySessionFixture.workspace_id ?? "ws_primary";
const SESSION_ID = primarySessionFixture.id;
const POST_STOP_MARKER_KIND = "transcript_marker.post_stop";

function sessionWithState(state: SessionState): SessionPayload {
  return { ...primarySessionFixture, state };
}

function textMessage(id: string, text: string): SessionMessage {
  return { id, role: "assistant", parts: [{ type: "text", text }] };
}

function postStopMarkerMessage(id: string): SessionMessage {
  return {
    id,
    role: "assistant",
    parts: [
      {
        type: "data-compozy-event",
        data: {
          type: "transcript_marker.created",
          session_id: SESSION_ID,
          turn_id: "turn-late",
          text: "Late agent output discarded after the session stopped.",
          title: POST_STOP_MARKER_KIND,
          raw: {
            kind: POST_STOP_MARKER_KIND,
            occurred_at: "2026-09-05T12:00:00Z",
            summary: "Late agent output discarded after the session stopped.",
            evidence: { event_type: "agent_message" },
          },
        },
      },
    ] as unknown as SessionMessage["parts"],
  };
}

function transcriptResponse(messages: SessionMessage[]): NormalizedSessionTranscriptResponse {
  const entries = messages.map((message, index) => ({
    message,
    sequence: index + 1,
    start_sequence: index + 1,
  }));
  return {
    entries,
    epoch: 1,
    generation: 1,
    has_older: false,
    limit: 200,
    max_sequence: entries.length,
  };
}

function seededTranscript(messages: SessionMessage[]): SessionTranscriptData {
  const response = transcriptResponse(messages);
  return { pages: [{ ...response, cursor: response.max_sequence }], pageParams: [undefined] };
}

function transcriptHasPostStopMarker(data: SessionTranscriptData | undefined): boolean {
  return (data?.pages[0]?.entries ?? []).some(entry =>
    JSON.stringify(entry.message).includes(POST_STOP_MARKER_KIND)
  );
}

function createQueryClient(): QueryClient {
  return new QueryClient({ defaultOptions: { queries: { retry: false } } });
}

/** A mounted session page: the detail read plus the transcript the live tail owns while live. */
function useMountedSessionPage(factory: (url: string) => SessionCatalogEventSource) {
  useSessionCatalogStreams({ eventSourceFactory: factory });
  const detail = useQuery(sessionDetailOptions(WORKSPACE_ID, SESSION_ID));
  const transcript = useInfiniteQuery(sessionTranscriptOptions(WORKSPACE_ID, SESSION_ID));
  return {
    detailState: detail.data?.state,
    loadOlder: transcript.fetchNextPage,
    transcript: transcript.data,
  };
}

class FakeCatalogEventSource implements SessionCatalogEventSource {
  readonly listeners = new Map<string, Set<EventListenerOrEventListenerObject>>();
  closed = false;

  constructor(readonly url: string) {}

  addEventListener(type: string, listener: EventListenerOrEventListenerObject) {
    const listeners = this.listeners.get(type) ?? new Set<EventListenerOrEventListenerObject>();
    listeners.add(listener);
    this.listeners.set(type, listeners);
  }

  removeEventListener(type: string, listener: EventListenerOrEventListenerObject) {
    this.listeners.get(type)?.delete(listener);
  }

  emit(type: string, payload?: unknown) {
    const event =
      payload === undefined
        ? new Event(type)
        : new MessageEvent(type, { data: JSON.stringify(payload) });
    for (const listener of this.listeners.get(type) ?? []) {
      if (typeof listener === "function") listener(event);
      else listener.handleEvent(event);
    }
  }

  close() {
    this.closed = true;
  }
}

function wrapper(queryClient: QueryClient) {
  return ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
  );
}

describe("useSessionCatalogStreams", () => {
  beforeEach(() => vi.clearAllMocks());
  afterEach(() => {
    vi.useRealTimers();
    resetProfileViews();
  });

  it("Should tolerate brief reconnects and report sustained loss until recovery", () => {
    vi.useFakeTimers();
    const client = createQueryClient();
    const sources: FakeCatalogEventSource[] = [];
    const factory = (url: string) => {
      const source = new FakeCatalogEventSource(url);
      sources.push(source);
      return source;
    };
    const { result, rerender, unmount } = renderHook(
      () => useSessionCatalogStreams({ eventSourceFactory: factory }),
      { wrapper: wrapper(client) }
    );
    expect(result.current).toBe("connecting");
    act(() => sources[0]!.emit("open"));
    const statusKey = sessionKeys.catalogStreamStatus(sources[0]!.url);
    client.removeQueries({ queryKey: statusKey, exact: true });
    act(() => sources[0]!.emit("open"));
    expect(client.getQueryData(statusKey)).toBe("live");
    act(() => sources[0]!.emit("error"));
    rerender();
    expect(sources).toHaveLength(1);
    expect(result.current).toBe("live");
    void act(() => vi.advanceTimersByTime(9_999));
    act(() => sources[0]!.emit("open"));
    void act(() => vi.advanceTimersByTime(10_000));
    expect(result.current).toBe("live");

    act(() => sources[0]!.emit("error"));
    void act(() => vi.advanceTimersByTime(5_000));
    act(() => sources[0]!.emit("error"));
    void act(() => vi.advanceTimersByTime(5_000));
    expect(result.current).toBe("stale");
    act(() => sources[0]!.emit("open"));
    expect(result.current).toBe("live");
    act(() => sources[0]!.emit("error"));
    unmount();
    void act(() => vi.advanceTimersByTime(10_000));
    expect(sources[0]!.closed).toBe(true);
    client.clear();
  });

  it("Should bound initial connection grace and reset it for a new scope", () => {
    vi.useFakeTimers();
    const client = createQueryClient();
    const sources: FakeCatalogEventSource[] = [];
    const factory = (url: string) => {
      const source = new FakeCatalogEventSource(url);
      sources.push(source);
      return source;
    };
    const { result, unmount } = renderHook(
      () => useSessionCatalogStreams({ eventSourceFactory: factory }),
      { wrapper: wrapper(client) }
    );
    void act(() => vi.advanceTimersByTime(10_000));
    expect(result.current).toBe("stale");
    void act(() => setProfileView({ kind: "profile", profile: "other" }));
    expect(result.current).toBe("connecting");
    act(() => sources[0]!.emit("error"));
    act(() => sources[1]!.emit("open"));
    void act(() => vi.advanceTimersByTime(10_000));
    expect(result.current).toBe("live");
    unmount();
    client.clear();
  });

  // Invariant: a poll the catalog stream covers drops to the safety cadence while that
  // stream is live for the read's profile scope, is re-read by the stream's wake, and
  // resumes its fallback poll once the stream goes stale.
  it("Should replace covered interaction polls with stream wakes only while the stream is live", async () => {
    vi.useFakeTimers();
    vi.mocked(fetchSessionPendingWithDescendants).mockResolvedValue([]);
    vi.mocked(fetchSessionInteractions).mockResolvedValue([]);
    const client = createQueryClient();
    let source: FakeCatalogEventSource | undefined;
    const factory = (url: string) => (source = new FakeCatalogEventSource(url));
    const { result, unmount } = renderHook(
      () => {
        useSessionCatalogStreams({ eventSourceFactory: factory });
        const streamCovered = useSessionCatalogStreamLive("default");
        // A session of another profile is outside this stream's scope.
        const foreignCovered = useSessionCatalogStreamLive("other");
        useQuery(sessionRelayedInteractionsOptions(WORKSPACE_ID, SESSION_ID, true, streamCovered));
        useQuery(
          sessionExpiredInteractionsOptions(WORKSPACE_ID, SESSION_ID, {
            undecidedRequestIds: new Set(["req_open"]),
            streamCovered,
          })
        );
        return { streamCovered, foreignCovered };
      },
      { wrapper: wrapper(client) }
    );
    const relayed = vi.mocked(fetchSessionPendingWithDescendants);
    const expired = vi.mocked(fetchSessionInteractions);
    const readCounts = () => ({
      canceled: expired.mock.calls.filter(([, , options]) => options?.status === "canceled").length,
      timedOut: expired.mock.calls.filter(([, , options]) => options?.status === "timed_out")
        .length,
    });
    const settle = (ms: number) => act(async () => void (await vi.advanceTimersByTimeAsync(ms)));

    await settle(1);
    expect(result.current.streamCovered).toBe(false);
    // Before the stream is live both reads keep their fallback polls.
    await settle(5_000);
    expect(readCounts()).toEqual({ canceled: 2, timedOut: 2 });

    act(() => source!.emit("open"));
    expect(result.current).toEqual({ streamCovered: true, foreignCovered: false });
    await settle(5_000);
    let relayedLive = relayed.mock.calls.length;
    let expiredLive = readCounts().canceled;
    // Only the 30s safety cadence remains, so neither 5s nor 15s fallback poll fires.
    await settle(15_000);
    expect(relayed).toHaveBeenCalledTimes(relayedLive);
    expect(readCounts()).toEqual({ canceled: expiredLive, timedOut: expiredLive });
    // The safety cadence still re-reads both covered reads while the stream stays live.
    await settle(15_000);
    expect(relayed).toHaveBeenCalledTimes(relayedLive + 1);
    expect(readCounts()).toEqual({ canceled: expiredLive + 1, timedOut: expiredLive + 1 });
    relayedLive = relayed.mock.calls.length;
    expiredLive = readCounts().canceled;

    // A catalog change in the read's workspace re-reads both; another workspace does not.
    act(() =>
      source!.emit("session_catalog_changed", {
        kind: "upserted",
        workspace_id: "ws_other",
        session_id: "sess_other",
      })
    );
    await settle(1);
    expect(relayed).toHaveBeenCalledTimes(relayedLive);
    act(() =>
      source!.emit("session_catalog_changed", {
        kind: "upserted",
        workspace_id: WORKSPACE_ID,
        session_id: "sess_child",
      })
    );
    await settle(5_000);
    expect(relayed).toHaveBeenCalledTimes(relayedLive + 1);
    expect(readCounts()).toEqual({ canceled: expiredLive + 1, timedOut: expiredLive + 1 });

    // Once the stream is lost past its grace the fallback polls return.
    act(() => source!.emit("error"));
    await settle(10_000);
    expect(result.current.streamCovered).toBe(false);
    await settle(15_000);
    expect(relayed.mock.calls.length).toBeGreaterThan(relayedLive + 1);
    expect(readCounts().canceled).toBeGreaterThan(expiredLive + 1);
    expect(readCounts().timedOut).toBeGreaterThan(expiredLive + 1);

    unmount();
    expect(client.getQueryData(sessionKeys.catalogStreamStatus(source!.url))).toBe("disabled");
    client.clear();
  });

  // Invariant: with its fast poll stopped, a covered read still observes a change that
  // arrives during an older read, and a failed read keeps a bounded retry.
  it("Should trail an in-flight covered read and retry a failed one while the stream is live", async () => {
    vi.useFakeTimers();
    let release: (rows: []) => void = () => {};
    const relayed = vi.mocked(fetchSessionPendingWithDescendants);
    relayed.mockResolvedValue([]);
    const client = createQueryClient();
    let source: FakeCatalogEventSource | undefined;
    const factory = (url: string) => (source = new FakeCatalogEventSource(url));
    const { unmount } = renderHook(
      () => {
        useSessionCatalogStreams({ eventSourceFactory: factory });
        const streamCovered = useSessionCatalogStreamLive("default");
        useQuery(sessionRelayedInteractionsOptions(WORKSPACE_ID, SESSION_ID, true, streamCovered));
      },
      { wrapper: wrapper(client) }
    );
    const settle = (ms: number) => act(async () => void (await vi.advanceTimersByTimeAsync(ms)));
    act(() => source!.emit("open"));
    await settle(5_000);
    const baseline = relayed.mock.calls.length;

    // A wake joins the read already in flight, then reads once more after it settles.
    relayed.mockImplementationOnce(() => new Promise(resolve => (release = resolve)));
    act(() => {
      void client.refetchQueries({
        queryKey: sessionKeys.interactions(WORKSPACE_ID, SESSION_ID, "descendants"),
      });
    });
    const upsert = { kind: "upserted", workspace_id: WORKSPACE_ID, session_id: "sess_child" };
    act(() => source!.emit("session_catalog_changed", upsert));
    await settle(5_000);
    expect(relayed).toHaveBeenCalledTimes(baseline + 1);
    const trailing = [{ id: "ask_trailing" }] as unknown as Awaited<
      ReturnType<typeof fetchSessionPendingWithDescendants>
    >;
    relayed.mockResolvedValueOnce(trailing);
    await act(async () => release([]));
    await settle(5_000);
    expect(relayed).toHaveBeenCalledTimes(baseline + 2);
    expect(
      client.getQueryData(sessionKeys.interactions(WORKSPACE_ID, SESSION_ID, "descendants"))
    ).toEqual(trailing);

    // A failed read is repaired by the bounded safety cadence without another wake.
    relayed.mockRejectedValueOnce(new Error("relayed unavailable"));
    act(() => source!.emit("session_catalog_changed", upsert));
    await settle(5_000);
    expect(relayed).toHaveBeenCalledTimes(baseline + 3);
    await settle(30_000);
    expect(relayed).toHaveBeenCalledTimes(baseline + 4);

    unmount();
    client.clear();
  });

  // UT-040: a pick, an auto pick or a finished check-in rereads that instance's report state.
  it("Should mark an updated instance's reports, check-ins and day cards stale, and only that instance's", () => {
    const queryClient = new QueryClient();
    const own = [
      agentKeys.instanceProjectedReports("ainst-1"),
      agentKeys.instanceCheckIns("ainst-1"),
      agentKeys.dayCards("ainst-1", "default", 14),
    ];
    const other = agentKeys.instanceProjectedReports("ainst-2");
    for (const key of [...own, other]) queryClient.setQueryData(key, []);
    const sources: FakeCatalogEventSource[] = [];
    const { unmount } = renderHook(
      () =>
        useSessionCatalogStreams({
          eventSourceFactory: url => {
            const source = new FakeCatalogEventSource(url);
            sources.push(source);
            return source;
          },
        }),
      { wrapper: wrapper(queryClient) }
    );

    const live = sources.find(source => !source.closed);
    act(() => {
      live?.emit("agent_instance.updated", agentInstanceFixture({ id: "ainst-1" }));
    });

    for (const key of own) expect(queryClient.getQueryState(key)?.isInvalidated).toBe(true);
    expect(queryClient.getQueryState(other)?.isInvalidated).toBe(false);
    unmount();
  });

  // UT-059 (US-006.EC-2): every window reads a parent's side chats through the same list keys, so
  // one `session_side_changed` for that parent rereads them all, and the side chat's own detail.
  it("Should reread a parent's side chat lists and that side chat on session_side_changed", () => {
    const queryClient = new QueryClient();
    const parentLists = [
      sessionKeys.sidesList(WORKSPACE_ID, SESSION_ID, false),
      sessionKeys.sidesList(WORKSPACE_ID, SESSION_ID, true),
    ];
    const otherList = sessionKeys.sidesList(WORKSPACE_ID, "sess-other", false);
    const sideDetail = sessionKeys.detail(WORKSPACE_ID, "sess-side-1");
    for (const key of [...parentLists, otherList]) queryClient.setQueryData(key, { sides: [] });
    queryClient.setQueryData(sideDetail, primarySessionFixture);
    const sources: FakeCatalogEventSource[] = [];
    const { unmount } = renderHook(
      () =>
        useSessionCatalogStreams({
          eventSourceFactory: url => {
            const source = new FakeCatalogEventSource(url);
            sources.push(source);
            return source;
          },
        }),
      { wrapper: wrapper(queryClient) }
    );

    act(() => {
      sources
        .find(source => !source.closed)
        ?.emit("session_side_changed", {
          name: "session_side_changed",
          kind: "upserted",
          workspace_id: WORKSPACE_ID,
          profile_id: "prof-1",
          session_id: SESSION_ID,
          side_session_id: "sess-side-1",
        });
    });

    for (const key of parentLists) expect(queryClient.getQueryState(key)?.isInvalidated).toBe(true);
    expect(queryClient.getQueryState(sideDetail)?.isInvalidated).toBe(true);
    expect(queryClient.getQueryState(otherList)?.isInvalidated).toBe(false);
    unmount();
  });

  // The dock shows the requests of subagents too, so a change of any session reads its list again.
  it("Should reread the credential requests on the screen once for a burst of changes", async () => {
    vi.useFakeTimers();
    const client = createQueryClient();
    const read = vi.fn().mockResolvedValue({ requests: [], recent: [] });
    let source: FakeCatalogEventSource | undefined;
    // A new factory opens a new stream, so all renders share this one, as in the app.
    const factory = (url: string) => (source = new FakeCatalogEventSource(url));
    const { unmount } = renderHook(
      () => {
        useSessionCatalogStreams({ eventSourceFactory: factory });
        useQuery({
          queryKey: credentialKeysFor().sessionRequests(SESSION_ID),
          queryFn: read,
          staleTime: Infinity,
        });
      },
      { wrapper: wrapper(client) }
    );
    const settle = (ms: number) => act(async () => void (await vi.advanceTimersByTimeAsync(ms)));
    await settle(1);
    expect(read).toHaveBeenCalledTimes(1);

    const change = { kind: "upserted", workspace_id: WORKSPACE_ID, session_id: "sess_child" };
    act(() => {
      source!.emit("session_catalog_changed", change);
      source!.emit("session_catalog_changed", change);
    });
    await settle(CREDENTIAL_REQUESTS_WAKE_MS);
    expect(read).toHaveBeenCalledTimes(2);

    unmount();
    client.clear();
  });

  // The daemon reports a start, a wait and an end of the desktop activity as a change of its session.
  // The status asks the desktop app for its list, so the frequent progress events must not read it.
  it("Should reread the desktop activity for a change of a session, and not for its progress", async () => {
    vi.useFakeTimers();
    const client = createQueryClient();
    const read = vi.fn().mockResolvedValue({ enabled: true });
    let source: FakeCatalogEventSource | undefined;
    const factory = (url: string) => (source = new FakeCatalogEventSource(url));
    const { unmount } = renderHook(
      () => {
        useSessionCatalogStreams({ eventSourceFactory: factory });
        useQuery({ queryKey: nativeAppKeys.status("default"), queryFn: read, staleTime: Infinity });
      },
      { wrapper: wrapper(client) }
    );
    const settle = (ms: number) => act(async () => void (await vi.advanceTimersByTimeAsync(ms)));
    await settle(1);
    expect(read).toHaveBeenCalledTimes(1);

    const change = { kind: "upserted", workspace_id: WORKSPACE_ID, session_id: SESSION_ID };
    act(() => source!.emit("session_catalog_changed", { ...change, activity_only: true }));
    await settle(NATIVE_APP_STATUS_WAKE_MS);
    expect(read).toHaveBeenCalledTimes(1);

    act(() => {
      source!.emit("session_catalog_changed", change);
      source!.emit("session_catalog_changed", change);
    });
    await settle(NATIVE_APP_STATUS_WAKE_MS);
    expect(read).toHaveBeenCalledTimes(2);

    unmount();
    client.clear();
  });

  // A side chat reports each tool call of its turn: the lists read once at the start and once per
  // interval, and the last change is always read.
  it("Should coalesce a burst of session_side_changed and read its last change", async () => {
    vi.useFakeTimers();
    const queryClient = new QueryClient();
    const sideDetail = sessionKeys.detail(WORKSPACE_ID, "sess-side-1");
    queryClient.setQueryData(sideDetail, primarySessionFixture);
    const invalidate = vi.spyOn(queryClient, "invalidateQueries");
    const detailReads = () =>
      invalidate.mock.calls.filter(
        ([filters]) => JSON.stringify(filters?.queryKey) === JSON.stringify(sideDetail)
      ).length;
    const sources: FakeCatalogEventSource[] = [];
    const factory = (url: string) => {
      const source = new FakeCatalogEventSource(url);
      sources.push(source);
      return source;
    };
    const { unmount } = renderHook(
      () => useSessionCatalogStreams({ eventSourceFactory: factory }),
      { wrapper: wrapper(queryClient) }
    );
    const change = () =>
      sources
        .find(source => !source.closed)
        ?.emit("session_side_changed", {
          name: "session_side_changed",
          kind: "upserted",
          workspace_id: WORKSPACE_ID,
          profile_id: "prof-1",
          session_id: SESSION_ID,
          side_session_id: "sess-side-1",
        });
    try {
      act(() => {
        for (let index = 0; index < 20; index += 1) change();
      });
      expect(detailReads()).toBe(1);

      void act(() => vi.advanceTimersByTime(SIDE_CHAT_REREAD_MS));
      expect(detailReads()).toBe(2);

      // Nothing changed since: the interval ends without another read, and the next change is fresh.
      void act(() => vi.advanceTimersByTime(SIDE_CHAT_REREAD_MS * 3));
      expect(detailReads()).toBe(2);
      act(() => {
        change();
        change();
      });
      expect(detailReads()).toBe(3);

      // The stream closes inside the interval: the waiting change is read, and no timer survives.
      unmount();
      expect(detailReads()).toBe(4);
      vi.advanceTimersByTime(SIDE_CHAT_REREAD_MS * 3);
      expect(detailReads()).toBe(4);
    } finally {
      vi.useRealTimers();
    }
  });

  // B-006: a User-scope side carries an empty workspace id; its reads live under the User selector.
  it("Should reread a User-scope side chat under the User selector on session_side_changed", () => {
    const queryClient = new QueryClient();
    const parentList = sessionKeys.sidesList(USER_SCOPE_SELECTOR, SESSION_ID, false);
    const sideDetail = sessionKeys.detail(USER_SCOPE_SELECTOR, "sess-side-1");
    queryClient.setQueryData(parentList, { sides: [] });
    queryClient.setQueryData(sideDetail, primarySessionFixture);
    const sources: FakeCatalogEventSource[] = [];
    const { unmount } = renderHook(
      () =>
        useSessionCatalogStreams({
          eventSourceFactory: url => {
            const source = new FakeCatalogEventSource(url);
            sources.push(source);
            return source;
          },
        }),
      { wrapper: wrapper(queryClient) }
    );

    act(() => {
      sources
        .find(source => !source.closed)
        ?.emit("session_side_changed", {
          name: "session_side_changed",
          kind: "upserted",
          workspace_id: "",
          profile_id: "prof-1",
          session_id: SESSION_ID,
          side_session_id: "sess-side-1",
        });
    });

    expect(queryClient.getQueryState(parentList)?.isInvalidated).toBe(true);
    expect(queryClient.getQueryState(sideDetail)?.isInvalidated).toBe(true);
    unmount();
  });

  it("Should keep late source status events behind the current connection generation", () => {
    const store = sessionCatalogStreamsLogic.createStore();
    const [connecting] = store.transition(store.getInitialSnapshot(), {
      type: "connectionRequested",
      connect: () => () => {},
    });
    const [reconnecting] = store.transition(connecting, {
      type: "connectionRequested",
      connect: () => () => {},
    });
    const [afterLateFailure] = store.transition(reconnecting, {
      type: "connectionStale",
      generation: connecting.context.generation,
    });

    expect(afterLateFailure.context.status).toBe("connecting");
  });

  it("Should own one server-scoped aggregate source and reconcile global sessions", () => {
    vi.useFakeTimers();
    const queryClient = new QueryClient();
    const invalidate = vi.spyOn(queryClient, "invalidateQueries");
    const betaDetail = sessionKeys.detail("ws_beta", "sess_beta");
    const globalDetail = sessionKeys.detail("", "sess_global");
    const untouched = [
      sessionKeys.detail("ws_other", "sess_beta"),
      sessionKeys.goal("ws_beta", "sess_beta"),
      sessionKeys.transcript("ws_beta", "sess_beta"),
      sessionKeys.transcript("", "sess_global"),
    ];
    for (const key of [betaDetail, globalDetail, ...untouched])
      queryClient.setQueryData(key, { state: "active" });
    const sources: FakeCatalogEventSource[] = [];
    const factory = (url: string) => {
      const source = new FakeCatalogEventSource(url);
      sources.push(source);
      return source;
    };
    const { unmount } = renderHook(
      () => useSessionCatalogStreams({ eventSourceFactory: factory }),
      { wrapper: wrapper(queryClient) }
    );

    // Both axes ride the URL: workspaces widened, profile scoped. The scope is
    // never omitted, so the daemon can never answer an unscoped subscription.
    expect(sources.map(source => source.url)).toEqual([
      "/api/sessions/catalog-stream?all_workspaces=true&profile=default",
    ]);

    act(() => {
      sources[0]?.emit("session_catalog_changed", {
        kind: "deleted",
        workspace_id: "ws_beta",
        session_id: "sess_beta",
      });
    });
    expect(invalidate).toHaveBeenCalledWith(
      expect.objectContaining({ queryKey: sessionKeys.workspaceLists("ws_beta") }),
      { cancelRefetch: false }
    );
    expect(invalidate).toHaveBeenCalledWith(
      expect.objectContaining({ queryKey: sessionKeys.workspaceLists("") }),
      { cancelRefetch: false }
    );
    expect(invalidate).toHaveBeenCalledWith(
      expect.objectContaining({ queryKey: sessionKeys.attentionSummary() }),
      { cancelRefetch: false }
    );
    expect(invalidate).toHaveBeenCalledWith(
      expect.objectContaining({ queryKey: notificationKeys.attentionRoot() }),
      { cancelRefetch: false }
    );
    expect(queryClient.getQueryState(betaDetail)?.isInvalidated).toBe(true);
    expect(queryClient.getQueryState(globalDetail)?.isInvalidated).toBe(false);
    for (const key of untouched) expect(queryClient.getQueryState(key)?.isInvalidated).toBe(false);
    invalidate.mockClear();
    act(() => {
      sources[0]?.emit("session_catalog_changed", {
        kind: "upserted",
        workspace_id: "",
        session_id: "sess_global",
      });
    });
    void act(() => vi.advanceTimersByTime(5_000));
    expect(invalidate).toHaveBeenCalledWith(
      expect.objectContaining({ queryKey: sessionKeys.workspaceLists("") }),
      { cancelRefetch: false }
    );
    expect(queryClient.getQueryState(globalDetail)?.isInvalidated).toBe(true);
    for (const key of untouched) expect(queryClient.getQueryState(key)?.isInvalidated).toBe(false);
    // A subagent transition upserts its parent: a cold subagent list re-reads (trailing window).
    expect(invalidate).toHaveBeenCalledWith(
      { queryKey: sessionKeys.subagents("", "sess_global") },
      { cancelRefetch: false }
    );

    act(() => sources[0]?.emit("open"));
    expect(invalidate).toHaveBeenCalledWith(
      expect.objectContaining({ queryKey: sessionKeys.workspaceLists("") }),
      { cancelRefetch: false }
    );
    expect(invalidate).toHaveBeenCalledWith(
      expect.objectContaining({ queryKey: sessionKeys.attentionSummary() }),
      { cancelRefetch: false }
    );
    expect(invalidate).toHaveBeenCalledWith(
      expect.objectContaining({ queryKey: notificationKeys.attentionRoot() }),
      { cancelRefetch: false }
    );

    unmount();
    expect(sources[0]?.closed).toBe(true);
    expect([...sources[0]!.listeners.values()].every(listeners => listeners.size === 0)).toBe(true);
  });

  it("Should reconcile open detail and by-id reads from the daemon PR cache workspace wake", async () => {
    const queryClient = createQueryClient();
    const before = { ...primarySessionFixture, state: "stopped", branch: "topic" };
    const after = {
      ...before,
      pull_request: { ...before.pull_request, number: 42, state: "merged" },
    };
    const transcriptKey = sessionKeys.transcript(WORKSPACE_ID, SESSION_ID);
    queryClient.setQueryData(transcriptKey, seededTranscript([textMessage("m1", "Stopped")]));
    const read = vi.fn().mockResolvedValue(after);
    const keys = [
      sessionKeys.detail(WORKSPACE_ID, SESSION_ID),
      sessionKeys.byId(SESSION_ID, "default"),
    ];
    const unsubscribe = keys.map(queryKey =>
      new QueryObserver(queryClient, {
        queryKey,
        initialData: before,
        staleTime: Infinity,
        queryFn: read,
      }).subscribe(() => {})
    );
    const foreign = sessionKeys.byId("foreign", "default");
    queryClient.setQueryData(foreign, { ...before, id: "foreign", workspace_id: "other" });
    let source: FakeCatalogEventSource;
    const factory = (url: string) => (source = new FakeCatalogEventSource(url));
    const { unmount } = renderHook(
      () => useSessionCatalogStreams({ eventSourceFactory: factory }),
      { wrapper: wrapper(queryClient) }
    );
    act(() =>
      source.emit("session_catalog_changed", {
        kind: "layout",
        profile_id: "default",
        profile_name: "",
        workspace_id: WORKSPACE_ID,
        session_id: "",
      })
    );
    await waitFor(() => {
      for (const key of keys) expect(queryClient.getQueryData(key)).toEqual(after);
    });
    expect(read).toHaveBeenCalledTimes(2);
    expect(queryClient.getQueryState(transcriptKey)?.isInvalidated).toBe(false);
    expect(queryClient.getQueryState(foreign)?.isInvalidated).toBe(false);
    unmount();
    for (const stop of unsubscribe) stop();
  });

  it("Should invalidate idle layout reads in a bounded number of cache scans", () => {
    const client = createQueryClient();
    const source = new FakeCatalogEventSource("/events");
    const factory = () => source;
    const { unmount } = renderHook(
      () => useSessionCatalogStreams({ eventSourceFactory: factory }),
      {
        wrapper: wrapper(client),
      }
    );
    const keys = Array.from({ length: 200 }, (_, i) => {
      const id = "retained-" + i;
      const detail = sessionKeys.detail(WORKSPACE_ID, id);
      const byId = sessionKeys.byId(id, "default");
      const reads = [
        detail,
        byId,
        sessionKeys.linkedWork(WORKSPACE_ID, id),
        sessionKeys.processesForProfile(WORKSPACE_ID, id, "default"),
      ];
      for (const key of reads) client.setQueryData(key, { id, workspace_id: WORKSPACE_ID });
      return reads;
    }).flat();
    const untouched = [
      sessionKeys.transcript(WORKSPACE_ID, "retained-1"),
      sessionKeys.detail("other", "retained-1"),
      sessionKeys.forComputer("remote").byId("retained-1", "default"),
      sessionKeys.linkedWork(WORKSPACE_ID, "unopened"),
    ];
    for (const key of untouched) client.setQueryData(key, { workspace_id: WORKSPACE_ID });
    const scans = vi.spyOn(client.getQueryCache(), "getAll");
    try {
      act(() =>
        source.emit("session_catalog_changed", { kind: "layout", workspace_id: WORKSPACE_ID })
      );
      expect(keys.every(key => client.getQueryState(key)?.isInvalidated)).toBe(true);
      for (const key of untouched) expect(client.getQueryState(key)?.isInvalidated).toBe(false);
      // The catalog also wakes the workspace, aggregate, attention and process reads.
      expect(scans.mock.calls.length).toBeLessThanOrEqual(20);
    } finally {
      scans.mockRestore();
      unmount();
      client.clear();
    }
  });

  it("Should reconcile the workspace lists on a layout change without touching a session", () => {
    vi.useFakeTimers();
    const queryClient = createQueryClient();
    const invalidate = vi.spyOn(queryClient, "invalidateQueries");
    let source: FakeCatalogEventSource;
    const factory = (url: string) => (source = new FakeCatalogEventSource(url));
    renderHook(() => useSessionCatalogStreams({ eventSourceFactory: factory }), {
      wrapper: ({ children }: { children: ReactNode }) => (
        <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
      ),
    });
    act(() => {
      source.emit("session_catalog_changed", {
        kind: "layout",
        profile_id: "default",
        profile_name: "default",
        workspace_id: "ws_alpha",
        session_id: "",
      });
    });
    void act(() => vi.advanceTimersByTime(5_000));
    expect(invalidate).toHaveBeenCalledWith(
      expect.objectContaining({ queryKey: sessionKeys.workspaceLists("") }),
      { cancelRefetch: false }
    );
    expect(invalidate).not.toHaveBeenCalledWith({ queryKey: sessionKeys.byIdRoot("") });
  });

  it("Should reconcile only catalog scopes that can contain the changed session", async () => {
    vi.useFakeTimers();
    const queryClient = createQueryClient();
    const keys = [
      sessionBoardPageOptions({ workspace_id: "ws_alpha", profile: "default" }).queryKey,
      sessionFacetsOptions({ workspace_id: "ws_alpha", profile: "marketing" }).queryKey,
      sessionBoardPageOptions({ workspace_ids: ["ws_beta"], all_profiles: true }).queryKey,
      sessionFacetsOptions({ profile: "default" }).queryKey,
    ];
    const reads = keys.map(() => vi.fn(async () => []));
    const observers = keys.map(
      (queryKey, index) =>
        new QueryObserver(queryClient, {
          queryKey,
          queryFn: reads[index]!,
          initialData: [],
          staleTime: Infinity,
          retry: false,
        })
    );
    const unsubscribe = observers.map(observer => observer.subscribe(() => {}));
    let source: FakeCatalogEventSource;
    const { unmount } = renderHook(
      () =>
        useSessionCatalogStreams({
          eventSourceFactory: url => (source = new FakeCatalogEventSource(url)),
        }),
      { wrapper: wrapper(queryClient) }
    );
    await act(async () => {
      for (let index = 0; index < 30; index++)
        source.emit("session_catalog_changed", {
          kind: "upserted",
          workspace_id: "ws_alpha",
          profile_name: "default",
          session_id: `sess_${index}`,
        });
      await vi.advanceTimersByTimeAsync(5_000);
    });
    expect(reads[0]).toHaveBeenCalled();
    expect(reads[1]).not.toHaveBeenCalled();
    expect(reads[2]).not.toHaveBeenCalled();
    expect(reads[3]).toHaveBeenCalled();
    await act(async () => source.emit("open"));
    await act(async () => vi.advanceTimersByTimeAsync(5_000));
    expect(reads[1]).toHaveBeenCalled();
    expect(reads[2]).toHaveBeenCalled();
    unmount();
    for (const stop of unsubscribe) stop();
    queryClient.clear();
  });

  it("Should refresh isolated renames on the next tick and batch repeated edits for 25 ms", async () => {
    vi.useFakeTimers();
    const client = createQueryClient();
    const scope = { workspace_id: WORKSPACE_ID, profile: "default" };
    const listOptions = sessionCatalogPageQueryOptions(scope);
    const page: InferDataFromTag<unknown, typeof listOptions.queryKey> = {
      sessions: [primarySessionFixture],
      page: { limit: SESSION_BOARD_PAGE_SIZE, has_more: false, next_cursor: "" },
    };
    const read = vi.fn(async () => page);
    const observer = new QueryObserver(client, {
      ...listOptions,
      initialData: page,
      queryFn: read,
    });
    const stop = observer.subscribe(() => {});
    const reconciler = createCatalogReconciler(client);
    const rename = () =>
      reconciler.wake(WORKSPACE_ID, {
        kind: "upserted",
        workspace_id: WORKSPACE_ID,
        profile_name: scope.profile,
        session_id: SESSION_ID,
        name_changed: true,
      });
    try {
      rename();
      rename();
      expect(read).not.toHaveBeenCalled();
      await vi.advanceTimersByTimeAsync(0);
      expect(read).toHaveBeenCalledTimes(1);
      await vi.advanceTimersByTimeAsync(10);
      rename();
      rename();
      await vi.advanceTimersByTimeAsync(14);
      expect(read).toHaveBeenCalledTimes(1);
      await vi.advanceTimersByTimeAsync(1);
      expect(read).toHaveBeenCalledTimes(2);
      await vi.advanceTimersByTimeAsync(100);
      rename();
      await vi.advanceTimersByTimeAsync(0);
      expect(read).toHaveBeenCalledTimes(3);
    } finally {
      reconciler.close();
      stop();
      client.clear();
    }
  });

  it("Should promptly refresh visible renamed rows and retain a rename during an older read", async () => {
    vi.useFakeTimers();
    const client = createQueryClient();
    let source: FakeCatalogEventSource;
    const factory = (url: string) => (source = new FakeCatalogEventSource(url));
    const { unmount } = renderHook(
      () => useSessionCatalogStreams({ eventSourceFactory: factory }),
      { wrapper: wrapper(client) }
    );
    await act(async () => source.emit("open"));
    // A rename can arrive after the five-second catalog window has elapsed.
    await act(async () => vi.advanceTimersByTimeAsync(6_000));
    const scope = { workspace_id: "ws_alpha", profile: "default" };
    const boardKey = sessionBoardPageOptions(scope).queryKey;
    const row = { id: "session-alpha", name: "Original" };
    const oldPage = { pages: [{ sessions: [row] }] };
    const updated = { sessions: [{ ...row, name: "Renamed" }] };
    const prior = createDeferred<typeof oldPage>();
    const boardRead = vi
      .fn(async () => ({ pages: [updated] }))
      .mockImplementationOnce(() => prior.promise);
    const board = new QueryObserver(client, {
      queryKey: boardKey,
      queryFn: boardRead,
      initialData: oldPage,
      staleTime: Infinity,
    });
    const keys = [
      sessionCatalogPageQueryOptions({ workspace_ids: ["ws_alpha"], all_profiles: true }).queryKey,
      sessionBoardPageOptions({ ...scope, board_column: ["done"] }).queryKey,
      sessionBoardPageOptions({ ...scope, profile: "marketing" }).queryKey,
      sessionBoardPageOptions({ ...scope, workspace_id: "ws_beta" }).queryKey,
      sessionBoardPageOptions(scope, "remote-computer").queryKey,
    ];
    const reads = keys.map(() => vi.fn(async () => updated));
    const observers = keys.map(
      (queryKey, index) =>
        new QueryObserver(client, {
          queryKey,
          queryFn: reads[index]!,
          initialData: { sessions: index === 1 ? [] : [row] },
          staleTime: Infinity,
        })
    );
    const stop = [
      board.subscribe(() => {}),
      ...observers.map(observer => observer.subscribe(() => {})),
    ];
    const inFlight = board.refetch();
    await act(async () => {
      for (let n = 0; n < 30; n++) {
        source.emit("session_catalog_changed", {
          kind: "upserted",
          ...scope,
          profile_name: scope.profile,
          session_id: row.id,
          name_changed: true,
        });
      }
      await vi.advanceTimersByTimeAsync(1_000);
    });
    expect(boardRead).toHaveBeenCalledTimes(1);
    expect(reads.map(read => read.mock.calls.length)).toEqual([1, 0, 0, 0, 0]);
    await act(async () => {
      prior.resolve(oldPage);
      await inFlight;
      await vi.advanceTimersByTimeAsync(1_000);
    });
    expect(boardRead).toHaveBeenCalledTimes(2);
    expect(board.getCurrentResult().data).toEqual({ pages: [updated] });
    expect(reads.map(read => read.mock.calls.length)).toEqual([1, 0, 0, 0, 0]);
    // Newly matching searches and pages keep the normal catalog reconciliation.
    await act(async () => vi.advanceTimersByTimeAsync(5_000));
    expect(reads[1]).toHaveBeenCalledTimes(1);
    unmount();
    for (const unsubscribe of stop) unsubscribe();
    client.clear();
  });

  it("Should refresh overlapping list and board pages and defer a replacement to the regular refresh", async () => {
    vi.useFakeTimers();
    const client = createQueryClient();
    const scope = { workspace_id: WORKSPACE_ID, profile: "default" };
    const listOptions = sessionCatalogPageQueryOptions(scope);
    type OwnedCatalogPage = InferDataFromTag<unknown, typeof listOptions.queryKey>;
    const first: OwnedCatalogPage = {
      sessions: [{ ...primarySessionFixture, id: "other" }],
      page: { limit: SESSION_BOARD_PAGE_SIZE, has_more: true, next_cursor: "old" },
    };
    const last: OwnedCatalogPage = {
      sessions: [primarySessionFixture],
      page: { limit: SESSION_BOARD_PAGE_SIZE, has_more: false, next_cursor: "" },
    };
    const renamed: OwnedCatalogPage = {
      ...last,
      sessions: [{ ...primarySessionFixture, name: "Renamed" }],
    };
    const cursors: (string | undefined)[] = [];
    const board = new InfiniteQueryObserver(client, {
      ...sessionBoardPageOptions({ ...scope, board_column: ["working"] }),
      initialData: { pages: [first, last], pageParams: [undefined, "old"] },
      queryFn: async ({ pageParam }) => {
        cursors.push(pageParam);
        return pageParam ? renamed : { ...first, page: { ...first.page, next_cursor: "fresh" } };
      },
    });
    const listRead = vi.fn(async () => renamed);
    const list = new QueryObserver(client, {
      ...listOptions,
      initialData: last,
      queryFn: listRead,
    });
    const aggregate = {
      ...sessionCatalogPageQueryOptions({ workspace_ids: [WORKSPACE_ID], all_profiles: true }),
      initialData: last,
      queryFn: vi.fn(async () => renamed),
    };
    const old = new QueryObserver(client, aggregate);
    const stop = [board.subscribe(() => {}), list.subscribe(() => {}), old.subscribe(() => {})];
    const reconciler = createCatalogReconciler(client);
    try {
      reconciler.wake(WORKSPACE_ID, {
        kind: "upserted",
        workspace_id: WORKSPACE_ID,
        profile_name: scope.profile,
        session_id: SESSION_ID,
        name_changed: true,
      });
      client.removeQueries({ queryKey: aggregate.queryKey, exact: true });
      const emptyPage: OwnedCatalogPage = { ...last, sessions: [] };
      const replacement = new QueryObserver(client, {
        ...aggregate,
        initialData: emptyPage,
      });
      stop.push(replacement.subscribe(() => {}));
      await vi.advanceTimersByTimeAsync(25);
      expect(listRead).toHaveBeenCalledTimes(1);
      expect(list.getCurrentResult().data).toEqual(renamed);
      expect(cursors).toEqual([undefined, "fresh"]);
      expect(board.getCurrentResult().data?.pages[1]).toEqual(renamed);
      expect(aggregate.queryFn).not.toHaveBeenCalled();
      expect(replacement.getCurrentResult().data).toEqual(emptyPage);
      // The replacement still participates in the next ordinary catalog refresh.
      await vi.advanceTimersByTimeAsync(5_000 - 25);
      expect(aggregate.queryFn).toHaveBeenCalledTimes(1);
      expect(replacement.getCurrentResult().data).toEqual(renamed);
    } finally {
      reconciler.close();
      for (const unsubscribe of stop) unsubscribe();
      client.clear();
    }
  });

  it("Should keep workspace and profile paired across a coalesced catalog wake", async () => {
    vi.useFakeTimers();
    const queryClient = createQueryClient();
    const keys = [
      sessionBoardPageOptions({ workspace_id: "ws_alpha", profile: "default" }).queryKey,
      sessionBoardPageOptions({ workspace_id: "ws_alpha", profile: "marketing" }).queryKey,
      sessionFacetsOptions({ workspace_id: "ws_beta", profile: "default" }).queryKey,
      sessionFacetsOptions({ workspace_id: "ws_beta", profile: "marketing" }).queryKey,
      sessionKeys.folders("ws_alpha", "default"),
      sessionKeys.folders("ws_alpha", "marketing"),
      sessionKeys.folders("ws_beta", "default"),
      sessionKeys.folders("ws_beta", "marketing"),
    ];
    const reads = keys.map(() => vi.fn(async () => []));
    const observers = keys.map(
      (queryKey, index) =>
        new QueryObserver(queryClient, {
          queryKey,
          queryFn: reads[index]!,
          initialData: [],
          staleTime: Infinity,
          retry: false,
        })
    );
    const unsubscribe = observers.map(observer => observer.subscribe(() => {}));
    let source: FakeCatalogEventSource;
    const factory = (url: string) => (source = new FakeCatalogEventSource(url));
    const { unmount } = renderHook(
      () => useSessionCatalogStreams({ eventSourceFactory: factory }),
      {
        wrapper: wrapper(queryClient),
      }
    );
    await act(async () => source.emit("open"));
    for (const read of reads) read.mockClear();
    await act(async () => {
      source.emit("session_catalog_changed", {
        kind: "upserted",
        workspace_id: "ws_alpha",
        profile_name: "default",
        session_id: "sess_alpha",
      });
      source.emit("session_catalog_changed", {
        kind: "upserted",
        workspace_id: "ws_beta",
        profile_name: "marketing",
        session_id: "sess_beta",
      });
      await vi.advanceTimersByTimeAsync(5_000);
    });
    for (const index of [0, 3, 4, 7]) expect(reads[index]).toHaveBeenCalledTimes(1);
    for (const index of [1, 2, 5, 6]) expect(reads[index]).not.toHaveBeenCalled();
    unmount();
    for (const stop of unsubscribe) stop();
    queryClient.clear();
  });

  // #1044: a project-folder change names no workspace or session; only the layout rereads.
  it("Should reread project folders on a workspace layout change without waking the lists", () => {
    const queryClient = createQueryClient();
    const invalidate = vi.spyOn(queryClient, "invalidateQueries");
    let source: FakeCatalogEventSource;
    const factory = (url: string) => (source = new FakeCatalogEventSource(url));
    renderHook(() => useSessionCatalogStreams({ eventSourceFactory: factory }), {
      wrapper: ({ children }: { children: ReactNode }) => (
        <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
      ),
    });
    act(() => {
      source.emit("session_catalog_changed", {
        kind: "workspace_layout",
        profile_id: "default",
        profile_name: "default",
        workspace_id: "",
        session_id: "",
      });
    });
    expect(invalidate).toHaveBeenCalledWith({ queryKey: sessionKeys.workspaceLayouts() });
    expect(invalidate).not.toHaveBeenCalledWith(
      expect.objectContaining({ queryKey: sessionKeys.workspaceLists("") })
    );
  });

  // UT-003: Profile-scoped label_catalog wakes invalidate only the affected profile's catalog and
  // session lists, coalescing duplicates without touching unrelated profiles.
  it("Should invalidate only the affected profile's label catalog on label_catalog wakes (UT-003)", () => {
    const queryClient = createQueryClient();
    const invalidate = vi.spyOn(queryClient, "invalidateQueries");
    let source: FakeCatalogEventSource;
    const factory = (url: string) => (source = new FakeCatalogEventSource(url));
    renderHook(() => useSessionCatalogStreams({ eventSourceFactory: factory }), {
      wrapper: ({ children }: { children: ReactNode }) => (
        <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
      ),
    });
    act(() => {
      source.emit("session_catalog_changed", {
        kind: "label_catalog",
        profile_id: "work",
        profile_name: "work",
        workspace_id: "",
        session_id: "",
      });
    });
    expect(invalidate).toHaveBeenCalledWith({
      queryKey: sessionKeys.labelCatalogForProfile("work"),
    });
    expect(invalidate).not.toHaveBeenCalledWith({
      queryKey: sessionKeys.labelCatalogForProfile("default"),
    });
  });

  // Invariant: a label rename in another window reaches this window's rows. The label_catalog
  // wake names a profile but no workspace, so it re-reads that profile's label-bearing reads in
  // every workspace. Plain facets carry no label data and keep their single read per wake.
  it("Should re-read workspace-keyed label rows, not plain facets, on a label_catalog wake", async () => {
    const queryClient = createQueryClient();
    const reads = new Map<string, number>();
    const observe = (name: string, queryKey: readonly unknown[]) =>
      new QueryObserver(queryClient, {
        queryKey,
        initialData: { name },
        staleTime: Infinity,
        queryFn: async () => {
          reads.set(name, (reads.get(name) ?? 0) + 1);
          return { name };
        },
      }).subscribe(() => {});
    const unsubscribe = [
      observe(
        "rows",
        sessionCatalogOptions({ workspace_id: WORKSPACE_ID, profile: "work", include_labels: true })
          .queryKey
      ),
      observe(
        "other-profile-rows",
        sessionCatalogOptions({ workspace_id: WORKSPACE_ID, profile: "home", include_labels: true })
          .queryKey
      ),
      observe(
        "facets",
        sessionFacetsOptions({ workspace_id: WORKSPACE_ID, profile: "work", include_labels: true })
          .queryKey
      ),
    ];
    let source: FakeCatalogEventSource;
    const factory = (url: string) => (source = new FakeCatalogEventSource(url));
    const { unmount } = renderHook(
      () => useSessionCatalogStreams({ eventSourceFactory: factory }),
      { wrapper: wrapper(queryClient) }
    );

    act(() =>
      source.emit("session_catalog_changed", {
        kind: "label_catalog",
        profile_id: "work",
        profile_name: "work",
        workspace_id: "",
        session_id: "",
      })
    );

    await waitFor(() => expect(reads.get("rows")).toBe(1));
    expect(reads.get("other-profile-rows")).toBeUndefined();
    expect(reads.get("facets")).toBeUndefined();
    unmount();
    for (const stop of unsubscribe) stop();
  });

  it("Should replace an in-flight label catalog read when a newer label_catalog revision wakes and settle on the newest revision", async () => {
    const queryClient = createQueryClient();
    const sources: FakeCatalogEventSource[] = [];
    const factory = (url: string) => {
      const source = new FakeCatalogEventSource(url);
      sources.push(source);
      return source;
    };

    const priorityGroup = {
      id: "g-prio",
      name: "Priority",
      name_key: "priority",
      mode: "single" as const,
      position: 0,
    };
    const highLabel = {
      id: "l-high",
      name: "High",
      name_key: "high",
      color: "#F97316",
      group_id: "g-prio",
      position: 0,
      archived: false,
    };
    type CatalogSnapshot = {
      revision: string;
      groups: (typeof priorityGroup)[];
      labels: (typeof highLabel)[];
    };
    const c0: CatalogSnapshot = { revision: "c0", groups: [], labels: [] };
    const c1: CatalogSnapshot = { revision: "c1", groups: [priorityGroup], labels: [] };
    const c2: CatalogSnapshot = {
      revision: "c2",
      groups: [priorityGroup],
      labels: [highLabel],
    };

    const requests: Array<{
      signal: AbortSignal;
      resolve: (value: CatalogSnapshot) => void;
    }> = [];
    const defaultCatalogKey = sessionKeys.labelCatalog("default", false);
    const workCatalogKey = sessionKeys.labelCatalog("work", false);
    queryClient.setQueryData(defaultCatalogKey, c0);
    queryClient.setQueryData(workCatalogKey, c0);

    let workFetches = 0;
    const { result, unmount } = renderHook(
      () => {
        useSessionCatalogStreams({ eventSourceFactory: factory });
        const defaultCatalog = useQuery({
          queryKey: defaultCatalogKey,
          queryFn: ({ signal }) =>
            new Promise<CatalogSnapshot>(resolve => {
              requests.push({ signal, resolve });
            }),
          staleTime: 60_000,
        });
        const workCatalog = useQuery({
          queryKey: workCatalogKey,
          queryFn: async () => {
            workFetches += 1;
            return c0;
          },
          staleTime: 60_000,
        });
        return { defaultCatalog, workCatalog };
      },
      { wrapper: wrapper(queryClient) }
    );

    const stream = sources[0]!;
    act(() => stream.emit("open"));
    // Initial reconnect invalidation starts a fetch; settle it at c0 first.
    await waitFor(() => expect(requests).toHaveLength(1));
    await act(async () => {
      requests[0]!.resolve(c0);
    });
    await waitFor(() => expect(result.current.defaultCatalog.data?.revision).toBe("c0"));
    const workFetchesBefore = workFetches;

    // Wake 1 (c1: group Priority added, no labels yet) starts read #2.
    act(() => {
      stream.emit("session_catalog_changed", {
        kind: "label_catalog",
        profile_name: "default",
      });
    });
    await waitFor(() => expect(requests).toHaveLength(2));
    const rev1Req = requests[1]!;
    expect(rev1Req.signal.aborted).toBe(false);

    // Wake 2 (c2: label High added) arrives while read #2 is still in flight:
    // read #2 is cancelled and read #3 starts immediately.
    act(() => {
      stream.emit("session_catalog_changed", {
        kind: "label_catalog",
        profile_name: "default",
      });
    });
    await waitFor(() => expect(requests).toHaveLength(3));
    const rev2Req = requests[2]!;
    expect(rev1Req.signal.aborted).toBe(true);
    expect(rev2Req.signal.aborted).toBe(false);

    // Even if read #3 resolves with c2 first and superseded read #2 later resolves with stale c1,
    // the cache settles permanently on newest revision c2 (Priority + High) without waking "work".
    await act(async () => {
      rev2Req.resolve(c2);
    });
    await waitFor(() => expect(result.current.defaultCatalog.data?.revision).toBe("c2"));

    await act(async () => {
      rev1Req.resolve(c1);
      await Promise.resolve();
    });
    expect(result.current.defaultCatalog.data).toEqual(c2);
    expect(workFetches).toBe(workFetchesBefore);

    unmount();
    queryClient.clear();
  });

  // #1717: a history cleanup's progress names only its profile; the run rereads, the lists wait
  // for the per-session `deleted` events.
  it("Should reread the history cleanup run on its progress without waking the lists", () => {
    const queryClient = createQueryClient();
    const invalidate = vi.spyOn(queryClient, "invalidateQueries");
    let source: FakeCatalogEventSource;
    const factory = (url: string) => (source = new FakeCatalogEventSource(url));
    renderHook(() => useSessionCatalogStreams({ eventSourceFactory: factory }), {
      wrapper: ({ children }: { children: ReactNode }) => (
        <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
      ),
    });
    act(() => {
      source.emit("session_catalog_changed", {
        kind: "history_cleanup",
        profile_id: "default",
        profile_name: "default",
        workspace_id: "",
        session_id: "",
      });
    });
    expect(invalidate).toHaveBeenCalledWith({ queryKey: sessionKeys.historyCleanup() });
    expect(invalidate).not.toHaveBeenCalledWith(
      expect.objectContaining({ queryKey: sessionKeys.workspaceLists("") })
    );
  });

  it("Should bound catalog reads under continuous lifecycle activity and stop pending wakes on unmount", () => {
    vi.useFakeTimers();
    const queryClient = createQueryClient();
    const invalidate = vi.spyOn(queryClient, "invalidateQueries");
    let source: FakeCatalogEventSource;
    const factory = (url: string) => (source = new FakeCatalogEventSource(url));
    const { unmount } = renderHook(
      () => useSessionCatalogStreams({ eventSourceFactory: factory }),
      {
        wrapper: ({ children }: { children: ReactNode }) => (
          <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
        ),
      }
    );
    for (let second = 0; second < 60; second++) {
      act(() => {
        for (let frame = 0; frame < 20; frame++)
          source.emit("session_catalog_changed", {
            kind: "upserted",
            workspace_id: "ws_busy",
            session_id: "sess_busy",
          });
        vi.advanceTimersByTime(1_000);
      });
    }
    const statusKey = sessionKeys.catalogStreamStatus(source!.url);
    expect(queryClient.getQueryState(statusKey)?.dataUpdateCount).toBe(1);
    const reads = invalidate.mock.calls.filter(
      ([filters]) =>
        JSON.stringify(filters?.queryKey) === JSON.stringify(sessionKeys.workspaceLists(""))
    );
    expect(reads.length).toBeLessThanOrEqual(13);
    expect(reads.length).toBeGreaterThan(1);
    // M9: 1,200 parent upserts (progress bursts) collapse to one subagent-list read per window.
    const subagentReads = invalidate.mock.calls.filter(
      ([filters]) =>
        JSON.stringify(filters?.queryKey) ===
        JSON.stringify(sessionKeys.subagents("ws_busy", "sess_busy"))
    );
    expect(subagentReads.length).toBeLessThanOrEqual(60);
    expect(subagentReads.length).toBeGreaterThan(1);
    unmount();
    const before = invalidate.mock.calls.length;
    void act(() => vi.advanceTimersByTime(60_000));
    expect(invalidate.mock.calls).toHaveLength(before);
  });

  describe("progress on visible catalog rows", () => {
    const updated = { ...primarySessionFixture, updated_at: "2026-12-28T14:55:00Z" };
    const event = {
      kind: "upserted",
      activity_only: true,
      workspace_id: WORKSPACE_ID,
      session_id: SESSION_ID,
      profile_id: primarySessionFixture.profile_id,
      profile_name: primarySessionFixture.profile_name,
    };
    const settle = (ms: number) => act(async () => void (await vi.advanceTimersByTimeAsync(ms)));

    function mountProgressStream(supported = true) {
      vi.useFakeTimers();
      const client = createQueryClient();
      client.setQueryData(statusKeys.identity(), {
        capabilities: supported ? ["session_rows.v1"] : [],
      });
      vi.mocked(fetchSessionRows).mockResolvedValue({ sessions: [updated], missing: [] });
      const initialData = { sessions: [primarySessionFixture] };
      const read = vi.fn(async () => initialData);
      const key = sessionKeys.catalogPage({ workspace_id: WORKSPACE_ID });
      const observer = new QueryObserver<typeof initialData>(client, {
        queryKey: key,
        staleTime: Infinity,
        queryFn: read,
        initialData,
      });
      const unsubscribe = observer.subscribe(() => {});
      let stream!: FakeCatalogEventSource;
      const factory = (url: string) => (stream = new FakeCatalogEventSource(url));
      const { unmount } = renderHook(
        () => useSessionCatalogStreams({ eventSourceFactory: factory }),
        {
          wrapper: wrapper(client),
        }
      );
      return {
        client,
        read,
        observer,
        key,
        progress: (session_id = SESSION_ID) =>
          act(() => stream.emit("session_catalog_changed", { ...event, session_id })),
        emit: (type: string, payload?: unknown) => act(() => stream.emit(type, payload)),
        close() {
          unmount();
          unsubscribe();
          client.clear();
        },
      };
    }

    it.each([true, false])(
      "Should cap progress reads for one minute (visible = %s)",
      async visible => {
        const page = mountProgressStream();
        for (let second = 0; second < 60; second++) {
          page.progress(visible ? SESSION_ID : "not-in-this-list");
          await settle(1_000);
        }
        expect(fetchSessionRows).toHaveBeenCalledTimes(visible ? 60 : 0);
        expect(page.read).toHaveBeenCalledTimes(2);
        page.close();
      }
    );

    it.each(["missing", "reconnect", "older daemon"])(
      "Should recover with one full read on %s",
      async reason => {
        const page = mountProgressStream(reason !== "older daemon");
        if (reason === "missing") {
          vi.mocked(fetchSessionRows).mockResolvedValueOnce({
            sessions: [],
            missing: [SESSION_ID],
          });
        }
        page.progress();
        await settle(1);
        if (reason === "reconnect") {
          expect(page.read).not.toHaveBeenCalled();
          page.emit("error");
          page.emit("open");
        }
        await settle(60_000);
        expect(fetchSessionRows).toHaveBeenCalledTimes(reason === "older daemon" ? 0 : 1);
        expect(page.read).toHaveBeenCalledTimes(1);
        expect(page.observer.getCurrentResult().data?.sessions).toEqual([primarySessionFixture]);
        page.close();
      }
    );

    it("Should batch each visible ID once and split at the route limit", async () => {
      const page = mountProgressStream();
      const sessions = Array.from({ length: 101 }, (_, index) => ({
        ...primarySessionFixture,
        id: `row-${index}`,
      }));
      page.client.setQueryData(page.key, { sessions });
      vi.mocked(fetchSessionRows).mockImplementation(async query => ({
        sessions: sessions.filter(row => query.session_id.includes(row.id)),
        missing: [],
      }));
      for (const session of sessions) {
        page.progress(session.id);
        page.progress(session.id);
      }
      await settle(1);
      expect(vi.mocked(fetchSessionRows).mock.calls.map(([query]) => query.session_id)).toEqual([
        sessions.slice(0, 100).map(row => row.id),
        [sessions[100]!.id],
      ]);
      expect(page.read).not.toHaveBeenCalled();
      page.close();
    });

    it("Should retain progress that arrives while a page read is in flight", async () => {
      const page = mountProgressStream();
      const deferred = createDeferred<{ sessions: SessionPayload[] }>();
      page.read.mockReturnValueOnce(deferred.promise);
      page.emit("open");
      page.progress();
      await settle(1);
      expect(fetchSessionRows).not.toHaveBeenCalled();
      deferred.resolve({ sessions: [primarySessionFixture] });
      await settle(1_000);
      expect(fetchSessionRows).toHaveBeenCalledTimes(1);
      expect(page.observer.getCurrentResult().data?.sessions[0]?.updated_at).toBe(
        updated.updated_at
      );
      page.close();
    });

    it("Should defer all progress reads in a hidden window", async () => {
      const visibility = vi.spyOn(document, "visibilityState", "get").mockReturnValue("hidden");
      const page = mountProgressStream();
      try {
        page.progress();
        await settle(60_000);
        expect(fetchSessionRows).not.toHaveBeenCalled();
        expect(page.read).not.toHaveBeenCalled();
        visibility.mockReturnValue("visible");
        act(() => {
          document.dispatchEvent(new Event("visibilitychange"));
        });
        await settle(1);
        expect(page.read).toHaveBeenCalledTimes(1);
      } finally {
        visibility.mockRestore();
        page.close();
      }
    });

    it("Should let the normal attention read win over a late row response", async () => {
      const page = mountProgressStream();
      const deferred = createDeferred<Awaited<ReturnType<typeof fetchSessionRows>>>();
      vi.mocked(fetchSessionRows).mockReturnValueOnce(deferred.promise);
      page.emit("open");
      await settle(1);
      page.progress();
      await settle(100);
      expect(fetchSessionRows).toHaveBeenCalledOnce();
      const waiting = { ...primarySessionFixture, badge: "waiting-for-input" } as const;
      page.read.mockResolvedValueOnce({ sessions: [waiting] });
      page.emit("session_attention_changed", {
        session_id: SESSION_ID,
        workspace_id: WORKSPACE_ID,
        from: "running",
        to: waiting.badge,
        class: "needs-you",
        at: updated.updated_at,
      });
      await settle(4_898);
      expect(page.read).toHaveBeenCalledTimes(1);
      await settle(1);
      expect(page.read).toHaveBeenCalledTimes(2);
      deferred.resolve({ sessions: [updated], missing: [] });
      await settle(1);
      expect(page.observer.getCurrentResult().data?.sessions).toEqual([waiting]);
      page.close();
    });

    it("Should keep the label fields, position and cursor of each list in one row read", async () => {
      const page = mountProgressStream();
      const labeled = ["backend", "web"].map(id => {
        const labels = {
          label_root_id: SESSION_ID,
          label_revision: id,
          label_sort_key: {
            archived: false,
            created_at: updated.created_at,
            position: 1,
            root_id: SESSION_ID,
            value_id: id,
          },
          label_last_activity_at: primarySessionFixture.updated_at,
          session_labels: [
            {
              id,
              archived: false,
              name: id,
              name_key: id,
              position: 1,
              group_id: null,
              color: "blue",
            },
          ],
        };
        const initialData = {
          pageParams: [undefined],
          pages: [
            {
              sessions: [
                { ...primarySessionFixture, id: "before" },
                { ...primarySessionFixture, ...labels },
              ],
              page: { next_cursor: id },
            },
          ],
        };
        const queryKey = sessionKeys.catalogPage({
          workspace_id: WORKSPACE_ID,
          include_labels: true,
          q: id,
        });
        const observer = new QueryObserver<typeof initialData>(page.client, {
          queryKey,
          initialData,
          staleTime: Infinity,
        });
        return { observer, labels, unsubscribe: observer.subscribe(() => {}) };
      });
      page.progress();
      page.progress();
      await settle(1);
      expect(fetchSessionRows).toHaveBeenCalledTimes(1);
      expect(fetchSessionRows).toHaveBeenCalledWith(
        {
          workspace_id: WORKSPACE_ID,
          profile: event.profile_name,
          session_id: [SESSION_ID],
          include_health: false,
          include_capabilities: false,
        },
        expect.any(AbortSignal)
      );
      for (const { observer, labels, unsubscribe } of labeled) {
        const data = observer.getCurrentResult().data;
        expect(data?.pages[0]?.sessions.map(row => row.id)).toEqual(["before", SESSION_ID]);
        expect(data?.pages[0]?.sessions[1]).toMatchObject({
          ...labels,
          updated_at: updated.updated_at,
          catalogOrder: { updatedAt: primarySessionFixture.updated_at },
        });
        expect(data?.pages[0]?.page.next_cursor).toBe(labels.label_revision);
        unsubscribe();
      }
      page.close();
    });

    it.each(["profile", "workspace", "computer"])(
      "Should drop a late response after a change of %s",
      async scope => {
        const page = mountProgressStream();
        const deferred = createDeferred<Awaited<ReturnType<typeof fetchSessionRows>>>();
        vi.mocked(fetchSessionRows).mockReturnValueOnce(deferred.promise);
        page.progress();
        await settle(1);
        expect(fetchSessionRows).toHaveBeenCalledOnce();
        if (scope === "profile") {
          await act(() => setProfileView({ kind: "profile", profile: "marketing" }));
        } else {
          const queryKey =
            scope === "computer"
              ? sessionKeys.forComputer("remote").catalogPage({ workspace_id: WORKSPACE_ID })
              : sessionKeys.catalogPage({ workspace_id: "another-project" });
          page.observer.setOptions({
            queryKey,
            initialData: { sessions: [primarySessionFixture] },
            staleTime: Infinity,
          });
        }
        deferred.resolve({ sessions: [updated], missing: [] });
        await settle(1);
        expect(page.client.getQueryData(page.key)).toEqual({ sessions: [primarySessionFixture] });
        expect(page.observer.getCurrentResult().data?.sessions).toEqual([primarySessionFixture]);
        page.close();
      }
    );
  });

  describe("window focus", () => {
    let hasFocus: MockInstance<() => boolean>;
    beforeEach(() => {
      hasFocus = vi.spyOn(document, "hasFocus").mockReturnValue(false);
    });
    afterEach(() => hasFocus.mockRestore());

    // Exercise the owned DOM subscription at its I/O boundary. Dispatching to
    // every library listener also invokes SWR's import-time native timer with
    // the FocusEvent as its delay (swr@2.5.1), unrelated to this query owner.
    function renderBlurredWindow() {
      vi.useFakeTimers();
      const registrations = vi.spyOn(window, "addEventListener");
      const queryClient = createQueryClient();
      const invalidate = vi.spyOn(queryClient, "invalidateQueries");
      let source: FakeCatalogEventSource;
      const factory = (url: string) => (source = new FakeCatalogEventSource(url));
      const { unmount } = renderHook(
        () => useSessionCatalogStreams({ eventSourceFactory: factory }),
        { wrapper: wrapper(queryClient) }
      );
      const listener = (name: string) =>
        registrations.mock.calls.find(([type]) => type === name)?.[1] as EventListener;
      const focus = listener("focus");
      const blur = listener("blur");
      registrations.mockRestore();
      act(() => blur(new Event("blur")));
      return {
        focus: () => act(() => focus(new Event("focus"))),
        burst: () => {
          for (let frame = 0; frame < 100; frame++)
            source.emit("session_catalog_changed", {
              kind: "upserted",
              workspace_id: "ws_busy",
              session_id: "sess_busy",
            });
        },
        catalogReads: () =>
          invalidate.mock.calls.filter(
            ([filters]) =>
              JSON.stringify(filters?.queryKey) === JSON.stringify(sessionKeys.workspaceLists(""))
          ).length,
        unmount,
      };
    }

    it("Should defer catalog reads while unfocused and reconcile once focus returns", () => {
      const page = renderBlurredWindow();
      act(() => {
        page.burst();
        vi.advanceTimersByTime(60_000);
      });
      expect(page.catalogReads()).toBe(0);
      page.focus();
      expect(page.catalogReads()).toBe(1);
      page.unmount();
    });

    it("Should reconcile a waiting change when the focus returns to an embedded page", () => {
      const page = renderBlurredWindow();
      act(() => page.burst());
      expect(page.catalogReads()).toBe(0);
      // The operator clicks directly in the embedded page: this window receives no focus event.
      hasFocus.mockReturnValue(true);
      void act(() => vi.advanceTimersByTime(5_000));
      expect(page.catalogReads()).toBe(1);
      page.unmount();
    });

    it.each(["iframe", "webview"])(
      "Should keep the catalog live while the focus is in an embedded %s",
      element => {
        // A guest of the desktop app takes the focus out of the document. A frame does not.
        hasFocus.mockReturnValue(element === "iframe");
        const embedded = document.createElement(element);
        embedded.tabIndex = 0;
        document.body.append(embedded);
        embedded.focus();
        const page = renderBlurredWindow();
        act(() => page.burst());
        expect(page.catalogReads()).toBe(1);
        page.unmount();
        embedded.remove();
      }
    );
  });

  it.each([false, true])(
    "Should finish session reads during catalog bursts and retain the final wake (already fetching: %s)",
    async alreadyFetching => {
      const queryClient = createQueryClient();
      const reads: Array<{ signal: AbortSignal; resolve: (value: SessionPayload) => void }> = [];
      const keys = [
        sessionKeys.detail(WORKSPACE_ID, SESSION_ID),
        sessionKeys.byId(SESSION_ID, "default"),
      ];
      const unsubscribe = keys.map(queryKey =>
        new QueryObserver(queryClient, {
          queryKey,
          initialData: sessionWithState("active"),
          staleTime: Infinity,
          queryFn: ({ signal }) =>
            new Promise<SessionPayload>(resolve => reads.push({ signal, resolve })),
        }).subscribe(() => {})
      );
      let source: FakeCatalogEventSource;
      const factory = (url: string) => (source = new FakeCatalogEventSource(url));
      const { unmount } = renderHook(
        () => useSessionCatalogStreams({ eventSourceFactory: factory }),
        { wrapper: wrapper(queryClient) }
      );
      if (alreadyFetching) {
        for (const queryKey of keys) void queryClient.refetchQueries({ queryKey, exact: true });
      }
      act(() => {
        for (let frame = 0; frame < 200; frame++)
          source.emit("session_catalog_changed", {
            kind: "upserted",
            workspace_id: WORKSPACE_ID,
            session_id: SESSION_ID,
          });
      });
      expect({
        started: reads.length,
        aborted: reads.filter(read => read.signal.aborted).length,
      }).toEqual({ started: 2, aborted: 0 });
      await act(async () => {
        for (const read of reads.slice(0, 2)) read.resolve(sessionWithState("active"));
      });
      await waitFor(() => expect(reads).toHaveLength(4));
      await act(async () => {
        for (const read of reads.slice(2)) read.resolve(sessionWithState("stopped"));
      });
      await waitFor(() => {
        for (const key of keys)
          expect(queryClient.getQueryData<SessionPayload>(key)?.state).toBe("stopped");
      });
      expect(reads.every(read => !read.signal.aborted)).toBe(true);
      unmount();
      for (const stop of unsubscribe) stop();
      queryClient.clear();
    }
  );

  it("Should retain an attention wake until an inactive session prefetch settles", async () => {
    const queryClient = createQueryClient();
    const queryKey = sessionKeys.byId(SESSION_ID, "default");
    let resolveRead: (value: SessionPayload) => void = () => {};
    const read = vi.fn(
      () =>
        new Promise<SessionPayload>(resolve => {
          resolveRead = resolve;
        })
    );
    const options = { queryKey, queryFn: read, staleTime: Infinity };
    const prefetch = queryClient.fetchQuery(options);
    let source: FakeCatalogEventSource;
    const factory = (url: string) => (source = new FakeCatalogEventSource(url));
    const { unmount } = renderHook(
      () => useSessionCatalogStreams({ eventSourceFactory: factory }),
      { wrapper: wrapper(queryClient) }
    );
    act(() => {
      source.emit("session_attention_changed", {
        session_id: SESSION_ID,
        workspace_id: WORKSPACE_ID,
        from: "running",
        to: "done",
        class: "finished",
        at: "2026-10-17T12:00:00Z",
      });
    });
    expect(read).toHaveBeenCalledTimes(1);
    await act(async () => {
      resolveRead(sessionWithState("active"));
      await prefetch;
    });
    await waitFor(() => expect(queryClient.getQueryState(queryKey)?.isInvalidated).toBe(true));
    read.mockResolvedValue(sessionWithState("stopped"));
    const unsubscribe = new QueryObserver(queryClient, options).subscribe(() => {});
    await waitFor(() =>
      expect(queryClient.getQueryData<SessionPayload>(queryKey)?.state).toBe("stopped")
    );
    expect(read).toHaveBeenCalledTimes(2);
    unmount();
    unsubscribe();
    queryClient.clear();
  });

  // Invariant: a process notification during a read gets one trailing authoritative read.
  // Owner: catalog stream reconciliation; canonical suite: use-session-catalog-streams.
  it("Should reconcile a process change received during an older process read", async () => {
    const queryClient = createQueryClient();
    const queryKey = sessionKeys.processes(WORKSPACE_ID, SESSION_ID);
    let resolveRead!: (value: string[]) => void;
    const read = vi.fn(
      () =>
        new Promise<string[]>(resolve => {
          resolveRead = resolve;
        })
    );
    let source!: FakeCatalogEventSource;
    const factory = (url: string) => (source = new FakeCatalogEventSource(url));
    const { unmount } = renderHook(
      () => {
        useSessionCatalogStreams({ eventSourceFactory: factory });
        useQuery({ queryKey, queryFn: read, staleTime: Infinity, retry: false });
      },
      { wrapper: wrapper(queryClient) }
    );
    expect(read).toHaveBeenCalledTimes(1);
    act(() =>
      source.emit("session_catalog_changed", {
        kind: "upserted",
        workspace_id: WORKSPACE_ID,
        session_id: SESSION_ID,
      })
    );
    await act(async () => {
      resolveRead(["old"]);
    });
    await waitFor(() => expect(read).toHaveBeenCalledTimes(2));
    await act(async () => {
      resolveRead(["replacement"]);
    });
    await waitFor(() => expect(queryClient.getQueryData(queryKey)).toEqual(["replacement"]));
    expect(read).toHaveBeenCalledTimes(2);
    unmount();
    queryClient.clear();
  });

  it("Should refresh a stopped transcript while its process list is still fetching", async () => {
    const client = createQueryClient();
    const processRead = createDeferred<string[]>();
    const read = vi.fn(() => processRead.promise);
    const source = new FakeCatalogEventSource("/events");
    const factory = () => source;
    const remote = sessionKeys.forComputer("other");
    const transcript = sessionKeys.transcript(WORKSPACE_ID, SESSION_ID);
    client.setQueryData(sessionKeys.detail(WORKSPACE_ID, SESSION_ID), sessionWithState("stopped"));
    client.setQueryData(transcript, seededTranscript([]));
    const related = [
      sessionKeys.byId(SESSION_ID, "default"),
      sessionKeys.byId(SESSION_ID, "other-profile"),
      sessionKeys.linkedWork(WORKSPACE_ID, SESSION_ID),
    ];
    const unrelated = [
      remote.byId(SESSION_ID, "default"),
      remote.linkedWork(WORKSPACE_ID, SESSION_ID),
      remote.processesForProfile(WORKSPACE_ID, SESSION_ID, "default"),
      sessionKeys.linkedWork("another-project", SESSION_ID),
      sessionKeys.processesForProfile(WORKSPACE_ID, "another-session", "default"),
      sessionKeys.history(WORKSPACE_ID, SESSION_ID),
    ];
    for (const key of [...related, ...unrelated]) client.setQueryData(key, "retained");

    const { unmount } = renderHook(
      () => {
        useSessionCatalogStreams({ eventSourceFactory: factory });
        useQuery({
          queryKey: sessionKeys.processesForProfile(WORKSPACE_ID, SESSION_ID, "default"),
          queryHash: "custom-process-hash",
          queryFn: read,
          initialData: ["previous"],
          staleTime: Infinity,
        });
      },
      { wrapper: wrapper(client) }
    );
    try {
      act(() =>
        source.emit("session_catalog_changed", {
          kind: "upserted",
          workspace_id: WORKSPACE_ID,
          session_id: SESSION_ID,
        })
      );
      await waitFor(() => expect(client.getQueryState(transcript)?.isInvalidated).toBe(true));
      expect(read).toHaveBeenCalledTimes(1);
      expect(client.isFetching()).toBe(1);
      for (const key of related) expect(client.getQueryState(key)?.isInvalidated).toBe(true);
      for (const key of unrelated) expect(client.getQueryState(key)?.isInvalidated).toBe(false);
    } finally {
      await act(async () => {
        processRead.resolve(["updated"]);
        await processRead.promise;
      });
      unmount();
      client.clear();
    }
  });

  // Invariant: a link added or removed anywhere refreshes an open list with no new turn.
  // Owner: catalog stream reconciliation; canonical suite: use-session-catalog-streams.
  it("Should reread an open linked work list on a catalog upsert", async () => {
    const queryClient = createQueryClient();
    const queryKey = sessionKeys.linkedWork(WORKSPACE_ID, SESSION_ID);
    const read = vi.fn(async () => ({ items: [] }));
    let source!: FakeCatalogEventSource;
    const factory = (url: string) => (source = new FakeCatalogEventSource(url));
    const { unmount } = renderHook(
      () => {
        useSessionCatalogStreams({ eventSourceFactory: factory });
        useQuery({ queryKey, queryFn: read, staleTime: Infinity, retry: false });
      },
      { wrapper: wrapper(queryClient) }
    );
    await waitFor(() => expect(read).toHaveBeenCalledTimes(1));
    act(() =>
      source.emit("session_catalog_changed", {
        kind: "upserted",
        workspace_id: WORKSPACE_ID,
        session_id: SESSION_ID,
      })
    );
    await waitFor(() => expect(read).toHaveBeenCalledTimes(2));
    unmount();
    queryClient.clear();
  });

  // Invariant: a rewind, a clear or a delete from another client arrives only as a catalog event.
  // The search that shows the session rereads, and an answer that no screen shows is not kept.
  it("Should reread the shown search of a changed session and forget the other ones", async () => {
    const queryClient = createQueryClient();
    const answerWith = (id: string) => ({
      sessions: [],
      messages: [{ session: { id: "root" }, match: { session_id: id } }],
      targets: [],
    });
    const shownKey = sessionKeys.search({ q: "shown" });
    const unseenKey = sessionKeys.search({ q: "unseen" });
    const titleKey = sessionKeys.search({ q: "title" });
    const otherKey = sessionKeys.search({ q: "other" });
    queryClient.setQueryData(unseenKey, answerWith(SESSION_ID));
    queryClient.setQueryData(titleKey, {
      sessions: [{ session: { id: "root" }, match: { session_id: SESSION_ID } }],
      messages: [],
      targets: [],
    });
    queryClient.setQueryData(otherKey, answerWith("sess-other"));
    const answers: Array<(value: ReturnType<typeof answerWith>) => void> = [];
    const read = vi.fn(
      () =>
        new Promise<ReturnType<typeof answerWith>>(resolve => {
          answers.push(resolve);
        })
    );
    let source!: FakeCatalogEventSource;
    const factory = (url: string) => (source = new FakeCatalogEventSource(url));
    const { unmount } = renderHook(
      () => {
        useSessionCatalogStreams({ eventSourceFactory: factory });
        useQuery({ queryKey: shownKey, queryFn: read, staleTime: Infinity });
      },
      { wrapper: wrapper(queryClient) }
    );
    const change = (kind: "upserted" | "deleted") =>
      source.emit("session_catalog_changed", {
        kind,
        workspace_id: WORKSPACE_ID,
        session_id: SESSION_ID,
      });

    // The first answer started before the change, so it rereads once after it comes.
    act(() => change("upserted"));
    expect(queryClient.getQueryData(unseenKey)).toBeUndefined();
    expect(queryClient.getQueryData(titleKey)).toBeUndefined();
    expect(queryClient.getQueryData(otherKey)).toBeDefined();
    await act(async () => answers[0]?.(answerWith(SESSION_ID)));
    await waitFor(() => expect(read).toHaveBeenCalledTimes(2));
    await act(async () => answers[1]?.(answerWith(SESSION_ID)));
    await waitFor(() => expect(queryClient.isFetching({ queryKey: shownKey })).toBe(0));

    // A deleted session leaves the screen before the new answer.
    act(() => change("deleted"));
    await waitFor(() => expect(queryClient.getQueryData(shownKey)).toBeUndefined());
    await waitFor(() => expect(read).toHaveBeenCalledTimes(3));
    unmount();
    queryClient.clear();
  });

  // Invariant: a changed session keeps its rows during the new read. When that read fails, the rows
  // can have text that is gone, so they do not stay. Lost events of a reconnection are the same.
  it.each([
    ["a change", "session_catalog_changed"],
    ["a reconnection", "open"],
  ])("Should drop the rows of a search when the read after %s fails", async (_cause, event) => {
    const queryClient = createQueryClient();
    const answer = {
      sessions: [],
      messages: [{ session: { id: "root" }, match: { session_id: SESSION_ID } }],
      targets: [],
    };
    const second = createDeferred<typeof answer>();
    const read = vi.fn(() => second.promise).mockResolvedValueOnce(answer);
    let source!: FakeCatalogEventSource;
    const factory = (url: string) => (source = new FakeCatalogEventSource(url));
    const { result, unmount } = renderHook(
      () => {
        useSessionCatalogStreams({ eventSourceFactory: factory });
        const { data, isError } = useQuery({
          queryKey: sessionKeys.search({ q: "shown" }),
          queryFn: read,
          staleTime: Infinity,
        });
        return { data, isError };
      },
      { wrapper: wrapper(queryClient) }
    );
    await waitFor(() => expect(result.current.data).toEqual(answer));

    act(() =>
      source.emit(
        event,
        event === "open"
          ? undefined
          : { kind: "upserted", workspace_id: WORKSPACE_ID, session_id: SESSION_ID }
      )
    );
    await waitFor(() => expect(read).toHaveBeenCalledTimes(2));
    expect(result.current).toEqual({ data: answer, isError: false });

    await act(async () => second.reject(new Error("search unavailable")));
    await waitFor(() => expect(result.current).toEqual({ data: undefined, isError: true }));
    unmount();
    queryClient.clear();
  });

  it("Should start the first read of a search again after a reconnection", async () => {
    const queryClient = createQueryClient();
    const beforeRemoval = createDeferred<string>();
    const read = vi.fn(async () => "after the removal").mockReturnValueOnce(beforeRemoval.promise);
    let source!: FakeCatalogEventSource;
    const factory = (url: string) => (source = new FakeCatalogEventSource(url));
    const { result, unmount } = renderHook(
      () => {
        useSessionCatalogStreams({ eventSourceFactory: factory });
        return useQuery({
          queryKey: sessionKeys.search({ q: "shown" }),
          queryFn: read,
          staleTime: Infinity,
        }).data;
      },
      { wrapper: wrapper(queryClient) }
    );
    await waitFor(() => expect(read).toHaveBeenCalledTimes(1));

    act(() => source.emit("open"));
    await act(async () => beforeRemoval.resolve("removed text"));
    await waitFor(() => expect(result.current).toBe("after the removal"));
    expect(read).toHaveBeenCalledTimes(2);
    unmount();
    queryClient.clear();
  });

  it("Should preserve a final catalog wake after an in-flight snapshot finishes", async () => {
    vi.useFakeTimers();
    const queryClient = createQueryClient();
    let resolveRead: (value: string[]) => void = () => {};
    const read = vi.fn(
      () =>
        new Promise<string[]>(resolve => {
          resolveRead = resolve;
        })
    );
    let source: FakeCatalogEventSource;
    const factory = (url: string) => (source = new FakeCatalogEventSource(url));
    const { unmount } = renderHook(
      () => {
        useSessionCatalogStreams({ eventSourceFactory: factory });
        useQuery({
          queryKey: sessionKeys.workspaceLists(""),
          queryFn: read,
          initialData: [],
          staleTime: Infinity,
          retry: false,
        });
      },
      { wrapper: wrapper(queryClient) }
    );
    act(() => source.emit("open"));
    expect(read).toHaveBeenCalledTimes(1);
    act(() => {
      source.emit("session_catalog_changed", {
        kind: "upserted",
        workspace_id: "ws_busy",
        session_id: "sess_busy",
      });
      vi.advanceTimersByTime(5_000);
    });
    expect(read).toHaveBeenCalledTimes(1);
    await act(async () => {
      resolveRead(["old-snapshot"]);
      await Promise.resolve();
    });
    void act(() => vi.advanceTimersByTime(5_000));
    expect(read).toHaveBeenCalledTimes(2);
    await act(async () => {
      resolveRead(["reconciled"]);
      await Promise.resolve();
    });
    unmount();
  });

  it("Should re-read open monitor and project folder reads when the catalog stream reconnects", async () => {
    const queryClient = createQueryClient();
    const read = vi.fn(async () => ({ monitors: [] }));
    // A workspace_layout event missed while disconnected can fall outside the replay window.
    const readLayout = vi.fn(async () => ({ folders: [], placements: [] }));
    let source: FakeCatalogEventSource;
    const factory = (url: string) => (source = new FakeCatalogEventSource(url));
    const { unmount } = renderHook(
      () => {
        useSessionCatalogStreams({ eventSourceFactory: factory });
        useQuery({
          queryKey: sessionKeys.monitors("ws_mon", "sess_mon"),
          queryFn: read,
          staleTime: Infinity,
          retry: false,
        });
        useQuery({
          queryKey: sessionKeys.workspaceLayout("default"),
          queryFn: readLayout,
          staleTime: Infinity,
          retry: false,
        });
      },
      { wrapper: wrapper(queryClient) }
    );
    await waitFor(() => expect(read).toHaveBeenCalledTimes(1));
    await waitFor(() => expect(readLayout).toHaveBeenCalledTimes(1));
    act(() => source.emit("open"));
    await waitFor(() => expect(read).toHaveBeenCalledTimes(2));
    await waitFor(() => expect(readLayout).toHaveBeenCalledTimes(2));
    unmount();
  });

  it("Should keep catalog errors visible without activity bypassing thirty-second backoff", async () => {
    vi.useFakeTimers();
    const queryClient = createQueryClient();
    const read = vi.fn(async () => {
      throw new Error("catalog unavailable");
    });
    let source: FakeCatalogEventSource;
    const factory = (url: string) => (source = new FakeCatalogEventSource(url));
    const { result, unmount } = renderHook(
      () => {
        useSessionCatalogStreams({ eventSourceFactory: factory });
        return useQuery({
          queryKey: sessionKeys.workspaceLists(""),
          queryFn: read,
          initialData: [],
          staleTime: Infinity,
          retry: false,
        });
      },
      { wrapper: wrapper(queryClient) }
    );
    await act(async () => {
      source.emit("open");
      await Promise.resolve();
    });
    expect(read).toHaveBeenCalledTimes(1);
    for (let second = 0; second < 29; second++) {
      await act(async () => {
        source.emit("session_catalog_changed", {
          kind: "upserted",
          workspace_id: "ws_busy",
          session_id: "sess_busy",
        });
        vi.advanceTimersByTime(1_000);
        await Promise.resolve();
      });
    }
    expect(read).toHaveBeenCalledTimes(1);
    expect(result.current.error?.message).toBe("catalog unavailable");
    await act(async () => {
      vi.advanceTimersByTime(1_000);
      await Promise.resolve();
    });
    expect(read).toHaveBeenCalledTimes(2);
    unmount();
  });

  it("Should retry only blocked catalogs until a new wake includes healthy siblings", async () => {
    vi.useFakeTimers();
    const queryClient = createQueryClient();
    const failing = vi.fn(async () => {
      throw new Error("catalog unavailable");
    });
    const healthy = vi.fn(async () => []);
    let source: FakeCatalogEventSource;
    const factory = (url: string) => (source = new FakeCatalogEventSource(url));
    const { unmount } = renderHook(
      () => {
        useSessionCatalogStreams({ eventSourceFactory: factory });
        useQuery({
          queryKey: [...sessionKeys.workspaceLists(""), "failing"],
          queryFn: failing,
          initialData: [],
          staleTime: Infinity,
          retry: false,
        });
        useQuery({
          queryKey: [...sessionKeys.workspaceLists(""), "healthy"],
          queryFn: healthy,
          initialData: [],
          staleTime: Infinity,
          retry: false,
        });
      },
      { wrapper: wrapper(queryClient) }
    );
    await act(async () => {
      source.emit("open");
      await Promise.resolve();
    });
    expect(failing).toHaveBeenCalledTimes(1);
    expect(healthy).toHaveBeenCalledTimes(1);
    await act(async () => {
      source.emit("session_catalog_changed", {
        kind: "upserted",
        workspace_id: "ws_busy",
        session_id: "sess_busy",
      });
      vi.advanceTimersByTime(5_000);
      await Promise.resolve();
    });
    expect(healthy).toHaveBeenCalledTimes(2);
    for (let window = 0; window < 5; window++) {
      await act(async () => {
        vi.advanceTimersByTime(5_000);
        await Promise.resolve();
      });
      expect(healthy).toHaveBeenCalledTimes(2);
    }
    expect(failing).toHaveBeenCalledTimes(2);
    await act(async () => {
      source.emit("open");
      vi.advanceTimersByTime(5_000);
      await Promise.resolve();
    });
    expect(healthy).toHaveBeenCalledTimes(3);
    expect(failing).toHaveBeenCalledTimes(2);
    unmount();
  });

  it("Should reopen under the new profile and stop the old socket on a switch", () => {
    const queryClient = new QueryClient();
    const sources: FakeCatalogEventSource[] = [];
    const factory = (url: string) => {
      const source = new FakeCatalogEventSource(url);
      sources.push(source);
      return source;
    };
    const { unmount } = renderHook(
      () => useSessionCatalogStreams({ eventSourceFactory: factory }),
      { wrapper: wrapper(queryClient) }
    );
    expect(sources).toHaveLength(1);

    void act(() => setProfileView({ kind: "profile", profile: "marketing" }));

    // A second socket opens under the new scope, and the first one is closed —
    // leaving a profile's scope stops its stream writes (US-010.EC-2).
    expect(sources).toHaveLength(2);
    expect(sources[1]?.url).toBe(
      "/api/sessions/catalog-stream?all_workspaces=true&profile=marketing"
    );
    expect(sources[0]?.closed).toBe(true);
    expect([...sources[0]!.listeners.values()].every(listeners => listeners.size === 0)).toBe(true);

    void act(() => setProfileView({ kind: "aggregate" }));
    expect(sources[2]?.url).toBe(
      "/api/sessions/catalog-stream?all_workspaces=true&all_profiles=true"
    );
    expect(sources[1]?.closed).toBe(true);

    unmount();
  });

  it("Should route each named attention event to its handler exactly once (UT-078, UT-083, #2141)", () => {
    const queryClient = new QueryClient();
    const invalidate = vi.spyOn(queryClient, "invalidateQueries");
    const sources: FakeCatalogEventSource[] = [];
    const factory = (url: string) => {
      const source = new FakeCatalogEventSource(url);
      sources.push(source);
      return source;
    };
    const onAttentionEdge = vi.fn();
    const onOperatorNotification = vi.fn();
    const onMCPAuthGrantRejected = vi.fn();
    const alpha = { id: "ws_alpha" };
    const { unmount } = renderHook(
      () =>
        useSessionCatalogStreams({
          eventSourceFactory: factory,
          onAttentionEdge,
          onOperatorNotification,
          onMCPAuthGrantRejected,
        }),
      { wrapper: wrapper(queryClient) }
    );

    const edge = {
      session_id: "sess_alpha",
      workspace_id: alpha.id,
      from: "running",
      to: "waiting-for-input",
      class: "needs-you",
      at: "2026-07-13T12:04:00Z",
    };
    const notification = {
      notification_id: "ntf_1",
      session_id: "sess_alpha",
      workspace_id: alpha.id,
      title: "Deps audit done",
      body: "3 findings",
      at: "2026-07-13T12:05:00Z",
    };
    // An ended MCP sign-in names no session.
    const mcpAuth = {
      occurrence_id: "mcp_occ_1",
      profile_id: "00000000000000000000000000",
      profile_name: "default",
      workspace_id: "",
      title: "linear sign-in ended",
      body: "The provider ended this sign-in for manual (HTTP 400 invalid_grant). Sign in again.",
      at: "2026-07-13T12:06:00Z",
      mcp_auth: {
        target: { server_name: "linear", owner: "manual", scope: "user" },
        http_status: 400,
        oauth_error: "invalid_grant",
      },
    };

    act(() => {
      sources[0]?.emit("session_attention_changed", edge);
      sources[0]?.emit("operator_notification", notification);
      sources[0]?.emit("mcp_auth_grant_rejected", mcpAuth);
    });

    expect(onAttentionEdge).toHaveBeenCalledExactlyOnceWith(edge);
    expect(onOperatorNotification).toHaveBeenCalledExactlyOnceWith(notification);
    expect(onMCPAuthGrantRejected).toHaveBeenCalledExactlyOnceWith(mcpAuth);
    expect(invalidate).toHaveBeenCalledWith(
      expect.objectContaining({ queryKey: sessionKeys.workspaceLists(alpha.id) }),
      { cancelRefetch: false }
    );
    expect(invalidate).toHaveBeenCalledWith(
      expect.objectContaining({ queryKey: sessionKeys.workspaceLists("") }),
      { cancelRefetch: false }
    );
    expect(invalidate).toHaveBeenCalledWith(
      expect.objectContaining({ queryKey: sessionKeys.attentionSummary() }),
      { cancelRefetch: false }
    );
    expect(invalidate).toHaveBeenCalledWith(
      expect.objectContaining({ queryKey: notificationKeys.attentionRoot() }),
      { cancelRefetch: false }
    );

    // The server owns authorization; the client routes every valid frame it receives.
    act(() => {
      sources[0]?.emit("session_attention_changed", { ...edge, workspace_id: "ws_foreign" });
      sources[0]?.emit("operator_notification", { ...notification, workspace_id: "ws_foreign" });
    });
    expect(onAttentionEdge).toHaveBeenCalledTimes(2);
    expect(onOperatorNotification).toHaveBeenCalledTimes(2);

    // A malformed frame is dropped rather than delivered half-populated.
    act(() => {
      sources[0]?.emit("session_attention_changed", { session_id: "sess_alpha" });
      sources[0]?.emit("operator_notification", { notification_id: "ntf_2" });
      sources[0]?.emit("mcp_auth_grant_rejected", { ...mcpAuth, mcp_auth: undefined });
    });
    expect(onAttentionEdge).toHaveBeenCalledTimes(2);
    expect(onOperatorNotification).toHaveBeenCalledTimes(2);
    expect(onMCPAuthGrantRejected).toHaveBeenCalledOnce();

    unmount();
    expect(sources[0]?.listeners.get("session_attention_changed")?.size ?? 0).toBe(0);
    expect(sources[0]?.listeners.get("operator_notification")?.size ?? 0).toBe(0);
    expect(sources[0]?.listeners.get("mcp_auth_grant_rejected")?.size ?? 0).toBe(0);
  });

  it("Should keep handler identity out of the connection lifetime (UT-078)", () => {
    // A re-rendering notifier must never tear down and reopen the stream: that
    // would drop edges and restart the generation fence on every render.
    const queryClient = new QueryClient();
    const sources: FakeCatalogEventSource[] = [];
    const factory = (url: string) => {
      const source = new FakeCatalogEventSource(url);
      sources.push(source);
      return source;
    };
    const alpha = { id: "ws_alpha" };
    const first = vi.fn();
    const second = vi.fn();
    const { rerender } = renderHook(
      ({ handler }: { handler: () => void }) =>
        useSessionCatalogStreams({
          eventSourceFactory: factory,
          onAttentionEdge: handler,
        }),
      { initialProps: { handler: first }, wrapper: wrapper(queryClient) }
    );

    rerender({ handler: second });

    expect(sources).toHaveLength(1);
    act(() => {
      sources[0]?.emit("session_attention_changed", {
        session_id: "sess_alpha",
        workspace_id: alpha.id,
        from: "running",
        to: "failed",
        class: "needs-you",
        at: "2026-07-13T12:06:00Z",
      });
    });
    expect(first).not.toHaveBeenCalled();
    expect(second).toHaveBeenCalledTimes(1);
  });

  it.each(["catalog-first", "completed-read", "pending-read", "same-root", "reconnect"])(
    "Should refresh mounted files only for a location transition (%s)",
    async ordering => {
      // Invariant: externally changed CWD reaches the open mention picker without
      // navigation, while other session/workspace file caches remain untouched.
      // Owner: session catalog reconciliation; canonical stream suite.
      const queryClient = createQueryClient();
      const filesKey = sessionKeys.fileSearch(WORKSPACE_ID, SESSION_ID, "", 50);
      const otherKey = sessionKeys.fileSearch(WORKSPACE_ID, "sess_other", "", 50);
      const foreignKey = sessionKeys.fileSearch("ws_other", SESSION_ID, "", 50);
      queryClient.setQueryData(filesKey, ["root.txt"]);
      queryClient.setQueryData(otherKey, ["other.txt"]);
      queryClient.setQueryData(foreignKey, ["foreign.txt"]);
      queryClient.setQueryData(
        sessionKeys.detail(WORKSPACE_ID, SESSION_ID),
        sessionWithState("active")
      );
      vi.mocked(fetchSession).mockResolvedValue(sessionWithState("active"));
      const readFiles = vi.fn().mockResolvedValue(["checkout.txt"]);
      const sources: FakeCatalogEventSource[] = [];
      const factory = (url: string) => {
        const source = new FakeCatalogEventSource(url);
        sources.push(source);
        return source;
      };
      const { result } = renderHook(
        () => {
          useSessionCatalogStreams({ eventSourceFactory: factory });
          useQuery(sessionDetailOptions(WORKSPACE_ID, SESSION_ID));
          return useQuery({ queryKey: filesKey, queryFn: readFiles, staleTime: Infinity });
        },
        { wrapper: wrapper(queryClient) }
      );
      expect(result.current.data).toEqual(["root.txt"]);
      act(() => {
        sources[0]?.emit("session_catalog_changed", {
          kind: "upserted",
          workspace_id: WORKSPACE_ID,
          session_id: SESSION_ID,
        });
      });
      await waitFor(() => expect(fetchSession).toHaveBeenCalledTimes(1));
      await waitFor(() =>
        expect(
          queryClient.isFetching({ queryKey: sessionKeys.detail(WORKSPACE_ID, SESSION_ID) })
        ).toBe(0)
      );
      expect(readFiles).not.toHaveBeenCalled();
      const after = {
        ...sessionWithState("active"),
        ...(ordering === "same-root" ? {} : { worktree_id: "wt_new" }),
      };
      const detailKey = sessionKeys.detail(WORKSPACE_ID, SESSION_ID);
      vi.mocked(fetchSession).mockResolvedValue(after);
      if (ordering === "completed-read") {
        await act(() => queryClient.refetchQueries({ queryKey: detailKey, exact: true }));
      }
      let finishRead: ((value: SessionPayload) => void) | undefined;
      let pendingRead: Promise<void> | undefined;
      let oldFileSignal: AbortSignal | undefined;
      if (ordering === "pending-read") {
        vi.mocked(fetchSession).mockImplementationOnce(
          () =>
            new Promise(resolve => {
              finishRead = resolve;
            })
        );
        pendingRead = queryClient.refetchQueries({ queryKey: detailKey, exact: true });
        await waitFor(() => expect(finishRead).toBeDefined());
        readFiles.mockImplementationOnce(({ signal }: { signal: AbortSignal }) => {
          oldFileSignal = signal;
          return new Promise(() => {});
        });
        void queryClient.refetchQueries({ queryKey: filesKey, exact: true });
        await waitFor(() => expect(oldFileSignal).toBeDefined());
      }
      act(() => {
        // An ordinary upsert must not erase the following transition while a read settles.
        sources[0]?.emit("session_catalog_changed", {
          kind: "upserted",
          workspace_id: WORKSPACE_ID,
          session_id: SESSION_ID,
        });
        if (ordering === "reconnect") {
          sources[0]?.emit("error");
          sources[0]?.emit("open");
        } else {
          sources[0]?.emit("session_catalog_changed", {
            kind: "upserted",
            workspace_id: WORKSPACE_ID,
            session_id: SESSION_ID,
            execution_location_changed: true,
          });
        }
      });
      await waitFor(() => expect(result.current.data).toEqual(["checkout.txt"]));
      if (ordering === "pending-read") expect(oldFileSignal?.aborted).toBe(true);
      act(() => finishRead?.(after));
      await pendingRead;
      expect(readFiles).toHaveBeenCalledTimes(ordering === "pending-read" ? 2 : 1);
      expect(queryClient.getQueryState(otherKey)?.isInvalidated).toBe(ordering === "reconnect");
      expect(queryClient.getQueryState(foreignKey)?.isInvalidated).toBe(ordering === "reconnect");
      expect(fetchSessionTranscript).not.toHaveBeenCalled();
    }
  );

  it("Should drop the old checkout's files and Changes and reset the Review panel on a location transition", async () => {
    // Invariant: after the session's checkout changes, the Review panel never shows the previous
    // checkout's files, search or diffs, and nothing chosen there (focused change, Changes base) carries over. Other sessions keep theirs. Owner: catalog reconciliation.
    const queryClient = createQueryClient();
    const root = { kind: "session" as const, workspaceId: WORKSPACE_ID, sessionId: SESSION_ID };
    const entriesKey = filesKeys.entries(root, "", true);
    const contentKey = filesKeys.content(root, "a.ts", false);
    const changesKey = sessionChangesKeys.summary({
      workspaceId: WORKSPACE_ID,
      sessionId: SESSION_ID,
    });
    const otherKey = filesKeys.entries({ ...root, sessionId: "sess_other" }, "", true);
    for (const key of [entriesKey, contentKey, changesKey, otherKey]) {
      queryClient.setQueryData(key, { from: "old-checkout" });
    }
    vi.mocked(fetchSession).mockResolvedValue(sessionWithState("active"));
    requestSessionReviewChanges(SESSION_ID, { path: "a.ts" });
    sessionRightRegionStore.trigger.reviewPreferenceChanged({
      sessionId: SESSION_ID,
      patch: { base: "origin/old" },
    });
    const sources: FakeCatalogEventSource[] = [];
    const factory = (url: string) => {
      const source = new FakeCatalogEventSource(url);
      sources.push(source);
      return source;
    };
    const { result } = renderHook(
      () => {
        useSessionCatalogStreams({ eventSourceFactory: factory });
        return useSessionReviewPanelState(SESSION_ID);
      },
      { wrapper: wrapper(queryClient) }
    );
    expect(result.current.focusedChange?.path).toBe("a.ts");
    const rootKey = result.current.rootKey;

    act(() => {
      sources[0]?.emit("session_catalog_changed", {
        kind: "upserted",
        workspace_id: WORKSPACE_ID,
        session_id: SESSION_ID,
        execution_location_changed: true,
      });
    });

    await waitFor(() => expect(result.current.rootKey).toBe(rootKey + 1));
    await waitFor(() => expect(queryClient.getQueryData(entriesKey)).toBeUndefined());
    expect(queryClient.getQueryData(contentKey)).toBeUndefined();
    expect(queryClient.getQueryData(changesKey)).toBeUndefined();
    expect(queryClient.getQueryData(otherKey)).toEqual({ from: "old-checkout" });
    expect(result.current.focusedChange).toBeNull();
    expect(result.current.base).toBeUndefined();
    expect(result.current.rootKey).toBe(rootKey + 1);
  });

  it.each([false, true])(
    "Should wake a stopped session's mounted transcript after detail settles (upsert then layout during prior read: %s)",
    async interleaved => {
      // Invariant: the post-stop discard marker reaches an already-mounted transcript
      // without navigation, remount, reconnect, or polling — the catalog upsert re-reads
      // the detail and re-reads the transcript only once that read says the session is
      // no longer live. Cached live state that is already stale must never decide it.
      const queryClient = createQueryClient();
      const detailKey = sessionKeys.detail(WORKSPACE_ID, SESSION_ID);
      const transcriptKey = sessionKeys.transcript(WORKSPACE_ID, SESSION_ID);
      const foreignTranscriptKey = sessionKeys.transcript(WORKSPACE_ID, "sess_other");
      const otherWorkspaceTranscriptKey = sessionKeys.transcript("ws_other", SESSION_ID);
      queryClient.setQueryData(detailKey, sessionWithState("active"));
      queryClient.setQueryData(transcriptKey, seededTranscript([textMessage("m1", "Working…")]));
      queryClient.setQueryData(
        foreignTranscriptKey,
        seededTranscript([textMessage("f1", "Other")])
      );
      queryClient.setQueryData(
        otherWorkspaceTranscriptKey,
        seededTranscript([textMessage("w1", "Elsewhere")])
      );
      const foreignBefore = queryClient.getQueryData(foreignTranscriptKey);
      const otherWorkspaceBefore = queryClient.getQueryData(otherWorkspaceTranscriptKey);
      let resolveDetail: ((session: SessionPayload) => void) | undefined;
      vi.mocked(fetchSession).mockImplementation(
        () =>
          new Promise<SessionPayload>(resolve => {
            resolveDetail = resolve;
          })
      );
      vi.mocked(fetchSessionTranscript).mockResolvedValue(
        transcriptResponse([textMessage("m1", "Working…"), postStopMarkerMessage("late-1")])
      );
      const sources: FakeCatalogEventSource[] = [];
      const factory = (url: string) => {
        const source = new FakeCatalogEventSource(url);
        sources.push(source);
        return source;
      };
      const { result } = renderHook(() => useMountedSessionPage(factory), {
        wrapper: wrapper(queryClient),
      });
      expect(result.current.detailState).toBe("active");
      if (interleaved) {
        void queryClient.refetchQueries({ queryKey: detailKey, exact: true });
        await waitFor(() => expect(fetchSession).toHaveBeenCalledTimes(1));
      }

      act(() => {
        sources[0]?.emit("session_catalog_changed", {
          kind: "upserted",
          workspace_id: WORKSPACE_ID,
          session_id: SESSION_ID,
        });
        if (interleaved)
          sources[0]?.emit("session_catalog_changed", {
            kind: "layout",
            profile_id: "default",
            workspace_id: WORKSPACE_ID,
            session_id: "",
          });
      });

      await waitFor(() => expect(fetchSession).toHaveBeenCalledTimes(1));
      // The wake landed while the cache still said active: no transcript read yet, and
      // no fabricated stopped state either.
      expect(fetchSessionTranscript).not.toHaveBeenCalled();
      expect(queryClient.getQueryData<SessionPayload>(detailKey)?.state).toBe("active");

      if (interleaved) vi.mocked(fetchSession).mockResolvedValue(sessionWithState("stopped"));
      await act(async () => {
        resolveDetail?.(sessionWithState("stopped"));
      });

      await waitFor(() =>
        expect(transcriptHasPostStopMarker(result.current.transcript)).toBe(true)
      );
      expect(result.current.detailState).toBe("stopped");
      expect(fetchSession).toHaveBeenCalledTimes(interleaved ? 2 : 1);
      expect(fetchSessionTranscript).toHaveBeenCalledTimes(1);
      expect(fetchSessionTranscript).toHaveBeenCalledWith(
        WORKSPACE_ID,
        SESSION_ID,
        {},
        expect.any(AbortSignal)
      );
      expect(sources).toHaveLength(1);
      expect(queryClient.getQueryData(foreignTranscriptKey)).toBe(foreignBefore);
      expect(queryClient.getQueryData(otherWorkspaceTranscriptKey)).toBe(otherWorkspaceBefore);
    }
  );

  it("Should keep an older page that loads when a stopped session's transcript is read again", async () => {
    const queryClient = createQueryClient();
    const transcriptKey = sessionKeys.transcript(WORKSPACE_ID, SESSION_ID);
    const head = (messages: SessionMessage[]) => ({
      ...transcriptResponse(messages),
      entries: messages.map((message, index) => ({
        message,
        sequence: index + 2,
        start_sequence: index + 2,
      })),
      has_older: true,
      max_sequence: messages.length + 1,
      next_before_sequence: 2,
    });
    const first = head([textMessage("m2", "Recent work")]);
    queryClient.setQueryData(
      sessionKeys.detail(WORKSPACE_ID, SESSION_ID),
      sessionWithState("stopped")
    );
    queryClient.setQueryData<SessionTranscriptData>(transcriptKey, {
      pages: [{ ...first, cursor: first.max_sequence }],
      pageParams: [undefined],
    });
    vi.mocked(fetchSession).mockResolvedValue(sessionWithState("stopped"));
    const older = createDeferred<NormalizedSessionTranscriptResponse>();
    vi.mocked(fetchSessionTranscript).mockImplementation((_workspace, _id, request) =>
      request?.before_sequence === undefined
        ? Promise.resolve(head([textMessage("m2", "Recent work"), postStopMarkerMessage("late-1")]))
        : older.promise
    );
    const source = new FakeCatalogEventSource("/events");
    const factory = () => source;
    const { result, unmount } = renderHook(() => useMountedSessionPage(factory), {
      wrapper: wrapper(queryClient),
    });
    let load: ReturnType<typeof result.current.loadOlder> | undefined;
    act(() => {
      load = result.current.loadOlder();
    });
    await waitFor(() => expect(fetchSessionTranscript).toHaveBeenCalledTimes(1));
    act(() =>
      source.emit("session_catalog_changed", {
        kind: "upserted",
        workspace_id: WORKSPACE_ID,
        session_id: SESSION_ID,
      })
    );
    await waitFor(() => expect(fetchSession).toHaveBeenCalledTimes(1));
    // The detail says stopped here. The reread must still wait for the older page.
    await act(async () => {
      await new Promise(resolve => setTimeout(resolve, 0));
    });
    expect(queryClient.isFetching()).toBe(1);
    expect(fetchSessionTranscript).toHaveBeenCalledTimes(1);
    await act(async () => {
      older.resolve(transcriptResponse([textMessage("m1", "Old message")]));
      const loaded = await load;
      expect(loaded?.data?.pages).toHaveLength(2);
    });

    await waitFor(() => expect(transcriptHasPostStopMarker(result.current.transcript)).toBe(true));
    expect(result.current.transcript?.pages[1]?.entries.map(entry => entry.message.id)).toEqual([
      "m1",
    ]);
    unmount();
    queryClient.clear();
  });

  it("Should finish shared reads but discard old profile followups after the stream closes", async () => {
    const queryClient = createQueryClient();
    const detailKey = sessionKeys.detail(WORKSPACE_ID, SESSION_ID);
    queryClient.setQueryData(detailKey, sessionWithState("active"));
    queryClient.setQueryData(
      sessionKeys.transcript(WORKSPACE_ID, SESSION_ID),
      seededTranscript([textMessage("m1", "Working…")])
    );
    let resolveRead: (value: SessionPayload) => void = () => {};
    vi.mocked(fetchSession).mockImplementation(
      () =>
        new Promise<SessionPayload>(resolve => {
          resolveRead = resolve;
        })
    );
    vi.mocked(fetchSessionTranscript).mockResolvedValue(
      transcriptResponse([textMessage("m1", "Working…"), postStopMarkerMessage("late-1")])
    );
    const sources: FakeCatalogEventSource[] = [];
    const factory = (url: string) => {
      const source = new FakeCatalogEventSource(url);
      sources.push(source);
      return source;
    };
    const { unmount } = renderHook(() => useMountedSessionPage(factory), {
      wrapper: wrapper(queryClient),
    });
    const wake = { kind: "upserted", workspace_id: WORKSPACE_ID, session_id: SESSION_ID };
    act(() => {
      sources[0]!.emit("session_catalog_changed", wake);
      sources[0]!.emit("session_catalog_changed", wake);
      setProfileView({ kind: "profile", profile: "marketing" });
    });
    expect(sources).toHaveLength(2);
    expect(sources[0]!.closed).toBe(true);
    expect(fetchSession).toHaveBeenCalledTimes(1);
    const signal = vi.mocked(fetchSession).mock.calls[0]![2];
    expect(signal?.aborted).toBe(false);
    await act(async () => resolveRead(sessionWithState("stopped")));
    expect(queryClient.getQueryData<SessionPayload>(detailKey)?.state).toBe("stopped");
    expect(fetchSession).toHaveBeenCalledTimes(1);
    expect(fetchSessionTranscript).not.toHaveBeenCalled();

    vi.mocked(fetchSession).mockResolvedValue(sessionWithState("stopped"));
    act(() => sources[1]!.emit("session_catalog_changed", wake));
    await waitFor(() => expect(fetchSessionTranscript).toHaveBeenCalledTimes(1));
    expect(fetchSession).toHaveBeenCalledTimes(2);
    unmount();
    queryClient.clear();
  });

  it("Should leave a live session's transcript to the live tail on a catalog wake", async () => {
    const queryClient = createQueryClient();
    const detailKey = sessionKeys.detail(WORKSPACE_ID, SESSION_ID);
    const transcriptKey = sessionKeys.transcript(WORKSPACE_ID, SESSION_ID);
    queryClient.setQueryData(detailKey, sessionWithState("active"));
    queryClient.setQueryData(transcriptKey, seededTranscript([textMessage("m1", "Working…")]));
    const transcriptBefore = queryClient.getQueryData(transcriptKey);
    vi.mocked(fetchSession).mockResolvedValue(sessionWithState("active"));
    vi.mocked(fetchSessionTranscript).mockResolvedValue(
      transcriptResponse([postStopMarkerMessage("never")])
    );
    const sources: FakeCatalogEventSource[] = [];
    const factory = (url: string) => {
      const source = new FakeCatalogEventSource(url);
      sources.push(source);
      return source;
    };
    renderHook(() => useMountedSessionPage(factory), { wrapper: wrapper(queryClient) });

    act(() => {
      sources[0]?.emit("session_catalog_changed", {
        kind: "upserted",
        workspace_id: WORKSPACE_ID,
        session_id: SESSION_ID,
      });
    });
    await waitFor(() => expect(fetchSession).toHaveBeenCalledTimes(1));
    await waitFor(() => expect(queryClient.isFetching()).toBe(0));

    expect(fetchSessionTranscript).not.toHaveBeenCalled();
    expect(queryClient.getQueryData(transcriptKey)).toBe(transcriptBefore);

    // A deletion re-reads the detail but never wakes the transcript, even once the
    // authoritative read is no longer live.
    vi.mocked(fetchSession).mockResolvedValue(sessionWithState("stopped"));
    act(() => {
      sources[0]?.emit("session_catalog_changed", {
        kind: "deleted",
        workspace_id: WORKSPACE_ID,
        session_id: SESSION_ID,
      });
    });
    await waitFor(() => expect(fetchSession).toHaveBeenCalledTimes(2));
    await waitFor(() => expect(queryClient.isFetching()).toBe(0));

    expect(fetchSessionTranscript).not.toHaveBeenCalled();
  });

  it("Should keep the shell alive when global source construction fails", () => {
    const queryClient = new QueryClient();
    const factory = vi.fn(() => {
      throw new Error("EventSource unavailable");
    });

    renderHook(
      () =>
        useSessionCatalogStreams({
          eventSourceFactory: factory,
        }),
      { wrapper: wrapper(queryClient) }
    );

    expect(factory).toHaveBeenCalledTimes(1);
  });

  it("Should preserve a loaded second page on duplicate, out-of-order and reconnect label wakes without broadening on refresh failure (UT-003)", async () => {
    vi.useFakeTimers();
    const queryClient = createQueryClient();
    const sources: FakeCatalogEventSource[] = [];
    const factory = (url: string) => {
      const source = new FakeCatalogEventSource(url);
      sources.push(source);
      return source;
    };

    const page1 = {
      sessions: [{ ...sessionWithState("active"), id: "s-p1", name: "Page 1 root" }],
      page: { has_more: true, next_cursor: "cur-2", limit: 1, total: 2 },
    };
    const page2 = {
      sessions: [{ ...sessionWithState("stopped"), id: "s-p2", name: "Page 2 root" }],
      page: { has_more: false, next_cursor: "", limit: 1, total: 2 },
    };
    let catalogCall = 0;
    const key = sessionCatalogOptions({
      workspace_id: WORKSPACE_ID,
      profile: "default",
      include_labels: true,
    }).queryKey;
    queryClient.setQueryData(key, {
      pageParams: [undefined, "cur-2"],
      pages: [page1, page2],
    });

    const { result, unmount } = renderHook(
      () => {
        useSessionCatalogStreams({ eventSourceFactory: factory });
        return useInfiniteQuery({
          queryKey: key,
          initialPageParam: undefined as string | undefined,
          queryFn: async ({ pageParam }) => {
            catalogCall += 1;
            if (catalogCall > 2) throw new Error("catalog offline");
            return pageParam === "cur-2" ? page2 : page1;
          },
          getNextPageParam: last => (last.page.has_more ? last.page.next_cursor : undefined),
          staleTime: 60_000,
        });
      },
      { wrapper: wrapper(queryClient) }
    );

    const stream = sources[0]!;
    act(() => stream.emit("open"));

    // Duplicate + out-of-order label catalog wakes for default profile refresh while keeping BOTH pages.
    act(() => {
      stream.emit("session_catalog_changed", { kind: "label_catalog", profile_name: "default" });
      stream.emit("session_catalog_changed", { kind: "label_catalog", profile_name: "default" });
      stream.emit("session_catalog_changed", { kind: "label_catalog", profile_name: "other" });
    });
    await act(async () => void (await vi.advanceTimersByTimeAsync(5_000)));
    expect(catalogCall).toBeGreaterThanOrEqual(2);
    expect(result.current.data?.pages).toHaveLength(2);
    expect(result.current.data?.pages.flatMap(p => p.sessions.map(s => s.id))).toEqual([
      "s-p1",
      "s-p2",
    ]);

    // Reconnect wake fails to refresh -> existing 2 pages stay intact (never empty or broadened).
    act(() => {
      stream.emit("error");
      stream.emit("open");
      stream.emit("session_catalog_changed", {
        kind: "upserted",
        workspace_id: WORKSPACE_ID,
        session_id: "s-p1",
      });
    });
    await act(async () => void (await vi.advanceTimersByTimeAsync(5_000)));
    expect(catalogCall).toBeGreaterThanOrEqual(3);
    expect(result.current.data?.pages).toHaveLength(2);
    expect(result.current.data?.pages[0]?.sessions[0]?.id).toBe("s-p1");
    expect(result.current.data?.pages[1]?.sessions[0]?.id).toBe("s-p2");

    unmount();
    queryClient.clear();
  });
});

// UT-020. Invariant: a linked computer keeps its catalog reads live through one stream of its own,
// at most one read each second, and polls each 15 s only while that stream is not live.
describe("useSessionCatalogStreams for linked computers", () => {
  const COMPUTER_A = "cmp_a";
  const COMPUTER_B = "cmp_b";
  const upserted = (session: string, extra: object = {}) => ({
    kind: "upserted",
    workspace_id: "ws_remote",
    session_id: session,
    profile_id: "prf_1",
    profile_name: "default",
    ...extra,
  });

  beforeEach(() => {
    vi.clearAllMocks();
    vi.useFakeTimers();
  });
  afterEach(() => {
    vi.useRealTimers();
    resetProfileViews();
  });

  function linkedComputer(id: string, change: Partial<ComputerPayload> = {}): ComputerPayload {
    return { ...DEFAULT_COMPUTERS_LIST.computers[0]!, id, name: id, ...change };
  }

  const settle = (ms: number) => act(async () => void (await vi.advanceTimersByTimeAsync(ms)));

  /** The app shell with the facets read of this computer and of two linked computers. */
  async function mountShell() {
    const client = createQueryClient();
    const setComputers = (computers: ComputerPayload[]) =>
      client.setQueryData(computerRegistryKeys.list(), { ...DEFAULT_COMPUTERS_LIST, computers });
    setComputers([linkedComputer(COMPUTER_A), linkedComputer(COMPUTER_B)]);

    const sources: FakeCatalogEventSource[] = [];
    const eventSourceFactory = (url: string) => {
      const source = new FakeCatalogEventSource(url);
      sources.push(source);
      return source;
    };
    const readTimes: Record<string, number[]> = { local: [], [COMPUTER_A]: [], [COMPUTER_B]: [] };
    const facets = (computerId: string) => ({
      ...sessionFacetsOptions({ all_profiles: true }, computerId),
      queryFn: async () => {
        readTimes[computerId]!.push(Date.now());
        return {} as Awaited<ReturnType<typeof fetchSessionFacets>>;
      },
    });
    const onOperatorNotification = vi.fn();
    const { unmount } = renderHook(
      () => {
        useSessionCatalogStreams({ eventSourceFactory, onOperatorNotification });
        useQuery(facets("local"));
        useQuery(facets(COMPUTER_A));
        useQuery(facets(COMPUTER_B));
      },
      { wrapper: wrapper(client) }
    );
    await settle(1);
    return {
      client,
      sources,
      setComputers,
      unmount,
      onOperatorNotification,
      reads: (computerId: string) => readTimes[computerId]!.length,
      readTimes: (computerId: string) => readTimes[computerId]!,
      /** Every stream this computer has had, in order. */
      streams: (computerId: string) =>
        sources.filter(source => source.url.startsWith(`/c/${computerId}/`)),
    };
  }

  it("Should read at most one time each second in a burst of 50, and only the computer that changed", async () => {
    const shell = await mountShell();
    const [stream] = shell.streams(COMPUTER_A);
    act(() => {
      stream!.emit("open");
      shell.streams(COMPUTER_B)[0]!.emit("open");
    });
    await settle(2_000);
    const before = shell.reads(COMPUTER_A);
    const otherReads = { local: shell.reads("local"), b: shell.reads(COMPUTER_B) };

    // Fifty changes at one moment: one read now, and one that follows the last change.
    act(() => {
      for (let index = 0; index < 50; index += 1) {
        stream!.emit("session_catalog_changed", upserted(`sess_${index}`));
      }
    });
    await settle(1);
    expect(shell.reads(COMPUTER_A)).toBe(before + 1);
    await settle(1_500);
    expect(shell.reads(COMPUTER_A)).toBe(before + 2);

    // Fifty changes across five seconds.
    for (let index = 0; index < 50; index += 1) {
      act(() => stream!.emit("session_catalog_changed", upserted(`sess_${index}`)));
      await settle(100);
    }
    await settle(1_500);
    const times = shell.readTimes(COMPUTER_A).slice(before);
    expect(times.length).toBeGreaterThan(5);
    for (const [index, time] of times.slice(1).entries()) {
      expect(time - times[index]!).toBeGreaterThanOrEqual(1_000);
    }

    expect(shell.reads("local")).toBe(otherReads.local);
    expect(shell.reads(COMPUTER_B)).toBe(otherReads.b);
    shell.unmount();
    shell.client.clear();
  });

  it("Should join the progress wakes of a running turn, and read a state change at once", async () => {
    const shell = await mountShell();
    const [stream] = shell.streams(COMPUTER_A);
    act(() => stream!.emit("open"));
    await settle(2_000);
    const before = shell.reads(COMPUTER_A);

    for (let index = 0; index < 4; index += 1) {
      act(() =>
        stream!.emit("session_catalog_changed", upserted("sess_run", { activity_only: true }))
      );
      await settle(1_000);
    }
    expect(shell.reads(COMPUTER_A)).toBe(before);
    act(() => stream!.emit("session_catalog_changed", upserted("sess_run")));
    await settle(1);
    expect(shell.reads(COMPUTER_A)).toBe(before + 1);
    // The joined progress read comes at the end of its own window.
    await settle(2_000);
    expect(shell.reads(COMPUTER_A)).toBe(before + 2);
    shell.unmount();
    shell.client.clear();
  });

  it("Should poll each 15 seconds only while the stream is not live", async () => {
    const shell = await mountShell();
    const live = renderHook(() => useSessionCatalogStreamLive("default"), {
      wrapper: ({ children }: { children: ReactNode }) => (
        <QueryClientProvider client={shell.client}>
          <ComputerScopeContext.Provider value={COMPUTER_A}>
            {children}
          </ComputerScopeContext.Provider>
        </QueryClientProvider>
      ),
    });
    const [stream] = shell.streams(COMPUTER_A);

    // The stream has not opened yet.
    expect(live.result.current).toBe(false);
    let count = shell.reads(COMPUTER_A);
    await settle(15_100);
    expect(shell.reads(COMPUTER_A)).toBe(count + 1);

    act(() => stream!.emit("open"));
    await settle(1_000);
    expect(live.result.current).toBe(true);
    count = shell.reads(COMPUTER_A);
    await settle(60_000);
    expect(shell.reads(COMPUTER_A)).toBe(count);

    // Stream lost: one read covers the lost time, then the 15-second read runs.
    act(() => stream!.emit("error"));
    await settle(10_100);
    expect(live.result.current).toBe(false);
    expect(shell.reads(COMPUTER_A)).toBe(count + 1);
    await settle(15_100);
    expect(shell.reads(COMPUTER_A)).toBe(count + 2);
    await settle(15_100);
    expect(shell.reads(COMPUTER_A)).toBe(count + 3);

    // Stream back: the read stops.
    act(() => stream!.emit("open"));
    await settle(1_000);
    expect(live.result.current).toBe(true);
    count = shell.reads(COMPUTER_A);
    await settle(60_000);
    expect(shell.reads(COMPUTER_A)).toBe(count);

    live.unmount();
    shell.unmount();
    shell.client.clear();
  });

  it.each([
    ["disconnects", [linkedComputer(COMPUTER_A, { status: "offline" })]],
    ["is disabled", [linkedComputer(COMPUTER_A, { enabled: false })]],
    ["loses the session permission", [linkedComputer(COMPUTER_A, { scopes: ["files:read"] })]],
    ["leaves the list", []],
  ])("Should close only the stream of a computer that %s", async (_reason, computerA) => {
    const shell = await mountShell();
    expect(shell.sources).toHaveLength(3);
    const [first] = shell.streams(COMPUTER_A);
    const [other] = shell.streams(COMPUTER_B);
    expect(first!.url).toBe(
      `/c/${COMPUTER_A}/api/sessions/catalog-stream?all_workspaces=true&all_profiles=true`
    );
    act(() => {
      first!.emit("open");
      other!.emit("open");
    });
    await settle(1_000);

    act(() => void shell.setComputers([...computerA, linkedComputer(COMPUTER_B)]));
    await settle(1);
    expect(first!.closed).toBe(true);
    expect(other!.closed).toBe(false);
    expect(shell.sources).toHaveLength(3);
    // The reads of the closed stream go back to their poll. The other stream still covers its own.
    const counts = { a: shell.reads(COMPUTER_A), b: shell.reads(COMPUTER_B) };
    await settle(15_100);
    expect(shell.reads(COMPUTER_A)).toBe(counts.a + 1);
    expect(shell.reads(COMPUTER_B)).toBe(counts.b);

    act(() => void shell.setComputers([linkedComputer(COMPUTER_A), linkedComputer(COMPUTER_B)]));
    await settle(1);
    expect(shell.streams(COMPUTER_A)).toHaveLength(2);
    expect(shell.streams(COMPUTER_B)).toHaveLength(1);

    shell.unmount();
    expect(shell.sources.every(source => source.closed)).toBe(true);
    shell.client.clear();
  });

  // Invariant: a view of every session pays for a whole read only after a gap (S35).
  it("Should read only the session that an event names, and every session after a reconnect", async () => {
    const shell = await mountShell();
    const requests: URLSearchParams[] = [];
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL) => {
        const url = new URL(
          input instanceof Request ? input.url : String(input),
          "http://localhost"
        );
        expect(url.pathname).toBe(`/c/${COMPUTER_A}/api/sessions`);
        requests.push(url.searchParams);
        const isDone = url.searchParams.get("board_column") === "done";
        return Response.json({
          sessions: isDone ? [] : [{ ...primarySessionFixture, id: "sess_a", lineage: null }],
          ancestors: [],
          page: { limit: 100, has_more: false, total: isDone ? 0 : 1 },
        });
      })
    );
    const [stream] = shell.streams(COMPUTER_A);
    const observer = new QueryObserver(shell.client, sessionCatalogAllPagesOptions({}, COMPUTER_A));
    const unsubscribe = observer.subscribe(() => undefined);
    /** The searches of the reads that `event` starts. A read of a board column has no search. */
    const searchesAfter = async (event: () => void) => {
      const before = requests.length;
      act(event);
      // The read after a progress event waits for the end of its own window of 5 seconds.
      await settle(6_000);
      return requests.slice(before).map(query => query.get("q"));
    };
    try {
      await searchesAfter(() => stream!.emit("open"));
      expect(observer.getCurrentResult().data?.sessions.map(({ id }) => id)).toEqual(["sess_a"]);

      const changed = () => stream!.emit("session_catalog_changed", upserted("sess_a"));
      expect(await searchesAfter(changed)).toEqual(["sess_a"]);
      const progress = upserted("sess_a", { activity_only: true });
      expect(await searchesAfter(() => stream!.emit("session_catalog_changed", progress))).toEqual([
        "sess_a",
      ]);
      const layout = { kind: "layout", workspace_id: "ws_remote" };
      expect(await searchesAfter(() => stream!.emit("session_catalog_changed", layout))).toEqual(
        []
      );
      expect(await searchesAfter(() => stream!.emit("open"))).toEqual([null, null]);
    } finally {
      unsubscribe();
      vi.unstubAllGlobals();
      shell.unmount();
      shell.client.clear();
    }
  });

  // Invariant: a linked computer gets at most one catalog request each second, and every named
  // session is read in the end. These are the requests of the adapter, not the runs of the query.
  it("Should send one catalog request each second for changes that are not on the newest page", async () => {
    const shell = await mountShell();
    const names = new Map(Array.from({ length: 130 }, (_, at) => [`sess_${at}`, `Before ${at}`]));
    const requests: { at: number; query: URLSearchParams }[] = [];
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL) => {
        const url = input instanceof Request ? input.url : String(input);
        const query = new URL(url, "http://localhost").searchParams;
        requests.push({ at: Date.now(), query });
        const search = query.get("q");
        const found = [...names].flatMap(([id, name], at) =>
          query.get("board_column") === "done" || (search && search !== id)
            ? []
            : [
                {
                  ...primarySessionFixture,
                  id,
                  name,
                  board_column: "working" as const,
                  lineage: null,
                  activity: null,
                  updated_at: new Date(Date.UTC(2026, 11, 28, 12, at)).toISOString(),
                },
              ]
        );
        if (query.get("sort") === "last_activity") found.reverse();
        const start = Number(query.get("cursor") ?? 0);
        const hasMore = start + 100 < found.length;
        return Response.json({
          sessions: found.slice(start, start + 100),
          ancestors: [],
          page: {
            limit: 100,
            has_more: hasMore,
            ...(hasMore ? { next_cursor: String(start + 100) } : {}),
            total: found.length,
          },
        });
      })
    );
    const [stream] = shell.streams(COMPUTER_A);
    const observer = new QueryObserver(shell.client, sessionCatalogAllPagesOptions({}, COMPUTER_A));
    const unsubscribe = observer.subscribe(() => undefined);
    try {
      act(() => stream!.emit("open"));
      await settle(6_000);
      expect(observer.getCurrentResult().data?.sessions).toHaveLength(130);

      requests.length = 0;
      // The newest page has only the last one.
      const changed = ["sess_0", "sess_1", "sess_2", "sess_3", "sess_129"];
      for (const id of changed) names.set(id, `After ${id}`);
      act(() => {
        for (const id of changed) stream!.emit("session_catalog_changed", upserted(id));
      });
      // Another session changes all the time and must not hold the older ones back.
      for (let second = 0; second < 12; second += 1) {
        await settle(1_000);
        act(() => stream!.emit("session_catalog_changed", upserted("sess_129")));
      }
      await settle(3_000);

      const shown = observer.getCurrentResult().data?.sessions ?? [];
      const nameOf = new Map(shown.map(({ id, name }) => [id, name]));
      expect(changed.map(id => nameOf.get(id))).toEqual(changed.map(id => `After ${id}`));
      expect(shown).toHaveLength(130);
      const searches = requests.map(({ query }) => query.get("q"));
      expect(searches).toEqual(
        expect.arrayContaining([null, "sess_0", "sess_1", "sess_2", "sess_3"])
      );
      expect(requests.some(({ query }) => query.has("board_column"))).toBe(false);
      const gaps = requests.slice(1).map(({ at }, index) => at - requests[index]!.at);
      expect(Math.min(...gaps)).toBeGreaterThanOrEqual(1_000);
    } finally {
      unsubscribe();
      vi.unstubAllGlobals();
      shell.unmount();
      shell.client.clear();
    }
  });

  // Invariant: a live stream reduces the poll of a read only when it wakes that read.
  it("Should read the credential requests of a linked computer each 5 seconds with a live stream", async () => {
    const shell = await mountShell();
    const listReads: string[] = [];
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL) => {
        const url = new URL(
          input instanceof Request ? input.url : String(input),
          "http://localhost"
        );
        if (!url.pathname.endsWith("/api/credentials/requests")) {
          return Response.json({ error: "not found" }, { status: 404 });
        }
        listReads.push(url.pathname);
        return Response.json({ requests: [], recent: [], next_cursor: "" });
      })
    );
    shell.client.setQueryData(runtimeIdentityOptions(true, COMPUTER_A).queryKey, {
      ...runtimeIdentityFixture,
      capabilities: ["credentials.v1"],
    });
    // The detail of the session names its profile, so its stream can answer for it.
    shell.client.setQueryData(
      sessionDetailOptions(WORKSPACE_ID, SESSION_ID, COMPUTER_A).queryKey,
      sessionWithState("active")
    );
    act(() => shell.streams(COMPUTER_A)[0]!.emit("open"));
    await settle(1_000);
    const credentials = renderHook(
      () =>
        useSessionCredentials(
          { computerId: COMPUTER_A, workspaceId: WORKSPACE_ID, sessionId: SESSION_ID },
          true
        ),
      { wrapper: wrapper(shell.client) }
    );
    try {
      await settle(1);
      expect(listReads).toEqual([`/c/${COMPUTER_A}/api/credentials/requests`]);
      await settle(15_100);
      expect(listReads).toHaveLength(4);
    } finally {
      credentials.unmount();
      vi.unstubAllGlobals();
      shell.unmount();
      shell.client.clear();
    }
  });

  it("Should add a message to the list of its computer and ignore unknown events without a read", async () => {
    const shell = await mountShell();
    const [stream] = shell.streams(COMPUTER_A);
    act(() => stream!.emit("open"));
    await settle(2_000);
    const before = shell.reads(COMPUTER_A);
    const message = {
      id: "msg_1",
      kind: "message" as const,
      created_at: new Date().toISOString(),
      from: { session_id: "sess_sender", title: "Sender" },
      to: { session_id: "sess_receiver", workspace_id: "ws_remote" },
    };
    const messagesOf = (computerId?: string) =>
      shell.client.getQueryData(sessionMessagesOptions(computerId).queryKey);
    for (const computerId of [undefined, COMPUTER_A]) {
      shell.client.setQueryData(sessionMessagesOptions(computerId).queryKey, []);
    }

    act(() => {
      stream!.emit("session.future", upserted("sess_1"));
      stream!.emit("session.message", { id: "msg_without_receiver" });
      stream!.emit("session.message", message);
      // The stream can send an event again after a reconnect.
      stream!.emit("session.message", message);
      // An older version gave no list for this computer.
      shell.streams(COMPUTER_B)[0]!.emit("session.message", message);
      // The computer that owns the session shows its own notices.
      stream!.emit("operator_notification", {
        notification_id: "ntf_1",
        session_id: "sess_1",
        workspace_id: "ws_remote",
        title: "Done",
        at: "2026-12-28T12:00:00Z",
      });
    });
    expect(messagesOf(COMPUTER_A)).toEqual([message]);
    expect(messagesOf()).toEqual([]);
    expect(messagesOf(COMPUTER_B)).toBeUndefined();
    await settle(10_000);
    expect(shell.onOperatorNotification).not.toHaveBeenCalled();
    expect(shell.reads(COMPUTER_A)).toBe(before);
    shell.unmount();
    shell.client.clear();
  });
});
