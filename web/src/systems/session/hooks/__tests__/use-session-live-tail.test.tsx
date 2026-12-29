import { sessionToolDetailOptions } from "../../lib/session-tool-details";
import { runtimeIdentityOptions } from "@/systems/status";
import { runtimeIdentityFixture } from "@/systems/status/mocks/fixtures";
import { createDeferred, createEventRecorder } from "@/test/event-recorder";
// Suite: useSessionLiveTail
// Invariants: the infinite transcript cache owns cursor/fences, preserves loaded history, and
// retains readonly array identity while the exact message sequence is unchanged; burst intake is
// bounded and reconciles from an authoritative cursor; Goal snapshot frames invalidate only their
// exact read models without mutating transcript pages. Over the Kanban board (#1052) delta bursts
// reread the session's own reads every time but the catalogs the board lists at most every 5 s.
// Owning layer: session live-tail query orchestration.
// Canonical suite: this hook's existing live-tail test suite.
// Boundary IN: REST transcript pages, transcript SSE frames, Goal/command frames, and terminal frames.
// Boundary OUT: real HTTP transport and final thread visuals.
import {
  focusManager,
  QueryClient,
  QueryClientProvider,
  QueryObserver,
  useQuery,
} from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import { createElement, type ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";
import { ComputerScopeContext } from "@/lib/computer-scope-context";
import { computersListOptions } from "@/systems/computers/lib/query-options";
import { DEFAULT_COMPUTERS_LIST } from "@/systems/computers/mocks/handlers";

import { primarySessionFixture, sessionTranscriptFixture } from "../../mocks/fixtures";
import {
  SessionWindowPresentationContext,
  type SessionWindowPresentation,
} from "../../contexts/session-window-presentation-context";
import { sessionKeys } from "../../lib/query-keys";
import { SESSION_BOARD_DRAWER_CATALOG_REFRESH_MS } from "../session-live-tail-runtime";
import {
  createSessionLiveQueryInvalidator,
  invalidateSessionMutationQueries,
} from "../../lib/session-query-invalidation";
import { sessionFacetsOptions } from "../../lib/session-catalog-options";
import { sessionUsageOptions } from "../../lib/query-options";
import { isSessionStreamLive } from "../../lib/session-stream-liveness";
import { isSessionTransportDisconnected } from "../../lib/session-transport";
import type { SessionTranscriptData } from "../../lib/session-transcript-query";
import type {
  NormalizedSessionTranscriptResponse,
  SessionEventPayload,
  SessionMessage,
  SessionPayload,
  SessionState,
  SessionTranscriptPage,
} from "../../types";
import {
  getSessionDebugCounters,
  resetSessionDebugTelemetry,
  SESSION_DEBUG_EVENTS,
} from "../../lib/session-observability";
import {
  FAILED_RECONNECT_RETRY_MS,
  MAX_RECONNECT_ATTEMPTS,
  RECONNECT_BASE_DELAY_MS,
  RECONNECT_MAX_DELAY_MS,
} from "../session-live-tail-store-contract";
import { expandTranscriptPatches } from "../session-live-tail-helpers";
import { createCatalogReconciler } from "../session-catalog-reconciliation";
import { useSessionLiveTail } from "../use-session-live-tail";
import type { SessionStreamEventSource } from "../use-session-live-tail";

vi.mock("../../adapters/session-api", async importOriginal => ({
  buildSessionStreamUrl: (await importOriginal<typeof import("../../adapters/session-api")>())
    .buildSessionStreamUrl,
  fetchSession: vi.fn(),
  fetchSessionEvents: vi.fn(),
  fetchSessionHistory: vi.fn(),
  fetchSessionRecap: vi.fn(),
  fetchSessionTranscript: vi.fn(),
  fetchSessionUsage: vi.fn(),
  fetchSessions: vi.fn(),
  SessionApiError: class SessionApiError extends Error {},
  SessionNotFoundError: class SessionNotFoundError extends Error {},
}));

import {
  fetchSession,
  fetchSessionTranscript,
  fetchSessionUsage,
} from "../../adapters/session-api";
import type { SubagentRoster } from "../../lib/subagent-roster";

function fixtureWorkspaceId(): string {
  const workspaceId = primarySessionFixture.workspace_id;
  if (!workspaceId) throw new Error("primary session fixture must include workspace_id");
  return workspaceId;
}

const WORKSPACE_ID = fixtureWorkspaceId();
const SESSION_ID = primarySessionFixture.id;
const STREAM_URL = `/api/workspaces/${WORKSPACE_ID}/sessions/${SESSION_ID}/stream?tool_images=reference&parts_patch=true&frames=transcript`;

class FakeSessionEventSource implements SessionStreamEventSource {
  readonly listeners = new Map<string, Set<EventListenerOrEventListenerObject>>();
  closed = false;
  onmessage: ((event: MessageEvent) => void) | null = null;
  onerror: ((event: Event) => void) | null = null;

  constructor(readonly url: string) {}

  addEventListener(type: string, listener: EventListenerOrEventListenerObject) {
    const listeners = this.listeners.get(type) ?? new Set<EventListenerOrEventListenerObject>();
    listeners.add(listener);
    this.listeners.set(type, listeners);
  }

  removeEventListener(type: string, listener: EventListenerOrEventListenerObject) {
    this.listeners.get(type)?.delete(listener);
  }

  emit(type: string, payload: unknown, lastEventId = "") {
    const event = { data: JSON.stringify(payload), lastEventId } as MessageEvent;
    for (const listener of this.listeners.get(type) ?? []) {
      if (typeof listener === "function") listener(event);
      else listener.handleEvent(event);
    }
  }

  close() {
    this.closed = true;
  }
}

function createQueryClient(): QueryClient {
  return new QueryClient({
    defaultOptions: {
      queries: { retry: false },
      mutations: { retry: false },
    },
  });
}

function createWrapper(queryClient: QueryClient) {
  return ({ children }: { children: ReactNode }) =>
    createElement(QueryClientProvider, { client: queryClient }, children);
}

function sessionWithState(state: SessionState): SessionPayload {
  return { ...primarySessionFixture, state };
}

function transcriptResponse(
  messages: SessionMessage[],
  options: {
    epoch?: number;
    generation?: number;
    firstSequence?: number;
    hasOlder?: boolean;
    limit?: number;
    nextBeforeSequence?: number;
  } = {}
): NormalizedSessionTranscriptResponse {
  const firstSequence = options.firstSequence ?? 1;
  const entries = messages.map((message, index) => ({
    message,
    sequence: firstSequence + index,
    start_sequence: firstSequence + index,
  }));
  const maxSequence = entries.at(-1)?.sequence ?? 0;
  return {
    entries,
    epoch: options.epoch ?? 1,
    generation: options.generation ?? 1,
    has_older: options.hasOlder ?? false,
    limit: options.limit ?? Math.max(messages.length, 200),
    max_sequence: maxSequence,
    ...(options.nextBeforeSequence === undefined
      ? {}
      : { next_before_sequence: options.nextBeforeSequence }),
  };
}

function transcriptPage(
  messages: SessionMessage[],
  options: Parameters<typeof transcriptResponse>[1] = {}
): SessionTranscriptPage {
  const response = transcriptResponse(messages, options);
  return { ...response, cursor: response.max_sequence };
}

function seededTranscriptData(...pages: SessionTranscriptPage[]): SessionTranscriptData {
  return { pages, pageParams: pages.map(() => undefined) };
}

function textMessage(id: string, text: string): SessionMessage {
  return { id, role: "assistant", parts: [{ type: "text", text }] };
}

function clarifyMessage(id: string): SessionMessage {
  return {
    id,
    role: "assistant",
    parts: [
      {
        type: "data-compozy-event",
        data: {
          type: "clarify",
          session_id: SESSION_ID,
          turn_id: "clarify:req-1",
          raw: {
            status: "pending",
            request: {
              request_id: "req-1",
              workspace_id: WORKSPACE_ID,
              session_id: SESSION_ID,
              agent_name: primarySessionFixture.agent_name,
              question: "Which path?",
              choices: ["Fast", "Safe"],
              asked_at: "2026-07-16T00:00:00Z",
              deadline: "2026-07-16T00:05:00Z",
            },
            at: "2026-07-16T00:00:00Z",
          },
        },
      },
    ] as unknown as SessionMessage["parts"],
  };
}

function clarifyDeltaFrame(message: SessionMessage) {
  return {
    cursor: 2,
    entries: [{ message, sequence: 2, start_sequence: 2 }],
    epoch: 1,
    generation: 1,
    has_more: false,
    max_sequence: 2,
    session_id: SESSION_ID,
  };
}

/** The daemon sends the stop of a session with no sequence and no event ID. */
function emitStop(
  source: FakeSessionEventSource | undefined,
  stop: Pick<SessionEventPayload, "failure" | "stop_detail" | "stop_reason">
) {
  source?.emit("session_stopped", {
    session_id: SESSION_ID,
    timestamp: "2026-07-07T12:00:00Z",
    type: "session_stopped",
    ...stop,
  });
}

function renderLiveTail(
  options: {
    computerId?: ComputerId;
    enabled?: boolean;
    queryClient?: QueryClient;
    presentation?: SessionWindowPresentation;
  } = {}
) {
  const queryClient = options.queryClient ?? createQueryClient();
  const opened = createEventRecorder<FakeSessionEventSource>();
  const eventSourceFactory = (url: string) => {
    const source = new FakeSessionEventSource(url);
    opened.record(source);
    return source;
  };
  const QueryWrapper = createWrapper(queryClient);
  const rendered = renderHook(
    () =>
      useSessionLiveTail({
        enabled: options.enabled,
        workspaceId: WORKSPACE_ID,
        sessionId: SESSION_ID,
        eventSourceFactory,
      }),
    {
      wrapper: ({ children }: { children: ReactNode }) =>
        createElement(
          ComputerScopeContext,
          { value: options.computerId ?? LOCAL_COMPUTER_ID },
          createElement(
            SessionWindowPresentationContext,
            { value: options.presentation ?? "window" },
            createElement(QueryWrapper, null, children)
          )
        ),
    }
  );
  return { ...rendered, queryClient, sources: opened.events, waitForSource: opened.waitForCount };
}

/** Drops the stream after each reopen until the view says that it gave up. */
async function exhaustReconnects({
  result,
  sources,
  waitForSource,
}: Pick<ReturnType<typeof renderLiveTail>, "result" | "sources" | "waitForSource">) {
  await act(async () => waitForSource(1));
  for (let attempt = 1; attempt <= MAX_RECONNECT_ATTEMPTS; attempt += 1) {
    act(() => sources.at(-1)?.onerror?.(new Event("error")));
    await act(async () => vi.advanceTimersByTimeAsync(RECONNECT_MAX_DELAY_MS));
  }
  act(() => sources.at(-1)?.onerror?.(new Event("error")));
  expect(sources).toHaveLength(MAX_RECONNECT_ATTEMPTS + 1);
  expect(result.current.transport.phase).toBe("failed");
}

function seedActiveSession(queryClient: QueryClient) {
  queryClient.setQueryData(
    sessionKeys.detail(WORKSPACE_ID, SESSION_ID),
    sessionWithState("active")
  );
}

describe("useSessionLiveTail", () => {
  it.each(["dynamic-tool", "tool-Read"])(
    "applies a metadata-only delta to a %s snapshot",
    async type => {
      vi.mocked(fetchSessionTranscript).mockResolvedValue(
        transcriptResponse([sessionTranscriptFixture[0]!])
      );
      const queryClient = createQueryClient();
      seedActiveSession(queryClient);
      const { result, sources } = renderLiveTail({ queryClient });
      await waitFor(() => expect(result.current.messages).toHaveLength(1));
      const entry = (sequence: number, toolTarget: string) => ({
        sequence,
        start_sequence: 2,
        message: {
          id: "live",
          role: "assistant",
          parts: [
            {
              type,
              toolName: "Read",
              toolCallId: "call",
              state: "input-available",
              input: {},
              providerMetadata: { compozy: { toolTarget, canonicalToolId: "Read" } },
            },
          ],
        },
      });
      const base = { epoch: 1, generation: 1, session_id: SESSION_ID };
      act(() =>
        sources[0]?.emit(
          "transcript_snapshot",
          {
            ...base,
            entries: [entry(2, "first")],
            max_sequence: 2,
            has_older: true,
            next_before_sequence: 2,
            reset: false,
          },
          "2"
        )
      );
      await waitFor(() =>
        expect(result.current.messages.at(-1)?.content[0]).toMatchObject({ toolTarget: "first" })
      );
      const first = result.current.messages.at(-1);
      act(() =>
        sources[0]?.emit(
          "transcript_delta",
          { ...base, entries: [entry(3, "second")], cursor: 3, max_sequence: 3, has_more: false },
          "3"
        )
      );
      await waitFor(() =>
        expect(result.current.messages.at(-1)?.content[0]).toMatchObject({
          toolTarget: "second",
          canonicalToolId: "Read",
        })
      );
      expect(result.current.messages.at(-1)).not.toBe(first);
    }
  );
  beforeEach(() => {
    vi.clearAllMocks();
    resetSessionDebugTelemetry();
    vi.mocked(fetchSession).mockResolvedValue(sessionWithState("active"));
    vi.mocked(fetchSessionTranscript).mockResolvedValue(transcriptResponse([]));
  });

  afterEach(() => {
    focusManager.setFocused(undefined);
    vi.useRealTimers();
    vi.restoreAllMocks();
    resetSessionDebugTelemetry();
  });

  it("Should release the cached result only after the last session window closes", async () => {
    const queryClient = createQueryClient();
    const first = renderLiveTail({ queryClient });
    const second = renderLiveTail({ queryClient });
    await waitFor(() => expect(first.result.current.status).toBe("success"));
    const key = sessionToolDetailOptions({
      workspaceId: WORKSPACE_ID,
      sessionId: SESSION_ID,
      computerId: LOCAL_COMPUTER_ID,
      epoch: 1,
      generation: 1,
      entryId: "entry",
      sequence: 8,
      callId: "read",
      profile: "one",
      profileSwitch: 0,
    }).queryKey;
    queryClient.setQueryData(key, { output: "record" });
    first.unmount();
    expect(queryClient.getQueryData(key)).toEqual({ output: "record" });
    second.unmount();
    expect(queryClient.getQueryData(key)).toBeUndefined();
  });

  it.each([true, false])(
    "Should negotiate tool references for both pages and the stream (supported %s)",
    async supported => {
      const queryClient = createQueryClient();
      queryClient.setQueryData(runtimeIdentityOptions().queryKey, {
        ...runtimeIdentityFixture,
        capabilities: supported ? ["tool_details.v1"] : [],
      });
      const { sources, waitForSource } = renderLiveTail({ queryClient });
      await waitForSource(1);
      const url = new URL(sources[0]!.url, "http://localhost");
      expect(url.searchParams.get("tool_details")).toBe(supported ? "reference" : null);
      expect(url.searchParams.get("tool_images")).toBe("reference");
      await waitFor(() => expect(fetchSessionTranscript).toHaveBeenCalled());
      expect(vi.mocked(fetchSessionTranscript).mock.calls[0]![2]).toEqual(
        supported ? { tool_details: "reference" } : {}
      );
    }
  );

  it("Should open the stream even when the initial transcript request fails", async () => {
    const transcriptError = new Error("transcript endpoint returned 500");
    vi.mocked(fetchSessionTranscript).mockRejectedValue(transcriptError);

    const { result, sources, waitForSource } = renderLiveTail();

    await waitForSource(1);
    expect(sources).toHaveLength(1);
    await waitFor(() => expect(result.current.isError).toBe(true));

    expect(sources[0]?.url).toBe(STREAM_URL);
    expect(result.current.error).toBe(transcriptError);
    expect(result.current.messages).toEqual([]);
    expect(getSessionDebugCounters()[SESSION_DEBUG_EVENTS.transcriptFetchFailed]).toBe(1);
  });

  it("Should recover a failed live transcript through the bounded polling refetch", async () => {
    vi.useFakeTimers();
    vi.mocked(fetchSessionTranscript)
      .mockRejectedValueOnce(new Error("transcript endpoint returned 500"))
      .mockResolvedValueOnce(transcriptResponse([sessionTranscriptFixture[0]!]));
    const queryClient = createQueryClient();
    seedActiveSession(queryClient);

    const { result } = renderLiveTail({ queryClient });

    await act(async () => {
      await vi.waitFor(() => expect(result.current.isError).toBe(true));
      await vi.advanceTimersByTimeAsync(5_000);
      await vi.waitFor(() => expect(result.current.messages).toHaveLength(1));
    });
    expect(fetchSessionTranscript).toHaveBeenCalledTimes(2);
    expect(fetchSessionTranscript).toHaveBeenNthCalledWith(
      2,
      WORKSPACE_ID,
      SESSION_ID,
      {},
      expect.any(AbortSignal)
    );
  });

  it("Should back off a transcript recovery that keeps failing", async () => {
    vi.useFakeTimers();
    vi.mocked(fetchSessionTranscript).mockRejectedValue(new Error("transcript failed validation"));
    const queryClient = createQueryClient();
    seedActiveSession(queryClient);

    const { result } = renderLiveTail({ queryClient });

    await act(async () => {
      await vi.waitFor(() => expect(result.current.isError).toBe(true));
    });
    const settledCalls = vi.mocked(fetchSessionTranscript).mock.calls.length;
    const callsAfter = async (ms: number) => {
      await act(async () => {
        await vi.advanceTimersByTimeAsync(ms);
      });
      return vi.mocked(fetchSessionTranscript).mock.calls.length - settledCalls;
    };

    expect(await callsAfter(5_000)).toBe(1);
    expect(await callsAfter(5_000)).toBe(1);
    expect(await callsAfter(5_000)).toBe(2);
    expect(await callsAfter(20_000)).toBe(3);
    expect(await callsAfter(40_000)).toBe(4);
    expect(await callsAfter(60_000)).toBe(5);
    expect(await callsAfter(60_000)).toBe(6);
  });

  it("Should start repair retries at the base delay and back off", async () => {
    vi.useFakeTimers();
    const queryClient = createQueryClient();
    seedActiveSession(queryClient);
    const { result, sources, waitForSource } = renderLiveTail({ queryClient });
    await act(async () => {
      await waitForSource(1);
      expect(sources).toHaveLength(1);
      await vi.waitFor(() => expect(result.current.isPending).toBe(false));
    });
    const repairTimes: number[] = [];
    vi.mocked(fetchSessionTranscript).mockImplementation(async () => {
      repairTimes.push(Date.now());
      throw new Error("transcript failed validation");
    });

    // A malformed message envelope cannot be salvaged by dropping parts, so the frame
    // fails to apply and the store repairs from the transcript.
    const malformed = {
      ...textMessage("m-bad", "bad"),
      role: "bogus",
    } as unknown as SessionMessage;
    act(() => sources[0]?.emit("transcript_delta", clarifyDeltaFrame(malformed), "2"));
    await act(async () => {
      await vi.advanceTimersByTimeAsync(40_000);
    });

    const gaps = repairTimes.slice(1).map((time, index) => time - repairTimes[index]!);
    expect(gaps).toEqual([5_000, 10_000, 20_000]);
  });

  it("Should finish an active transcript recovery before applying a terminal frame", async () => {
    vi.useFakeTimers();
    vi.mocked(fetchSession)
      .mockResolvedValueOnce(sessionWithState("active"))
      .mockResolvedValue(sessionWithState("stopped"));
    const recoveryStarted = createDeferred<void>();
    let recoveryResolved = false;
    let abortedBeforeResolution = false;
    let resolveRecovery: ((response: NormalizedSessionTranscriptResponse) => void) | undefined;
    vi.mocked(fetchSessionTranscript)
      .mockRejectedValueOnce(new Error("transcript endpoint returned 500"))
      .mockImplementationOnce(
        (_workspaceId, _sessionId, _query, signal) =>
          new Promise((resolve, reject) => {
            resolveRecovery = resolve;
            recoveryStarted.resolve();
            signal?.addEventListener(
              "abort",
              () => {
                abortedBeforeResolution = !recoveryResolved;
                reject(new DOMException("Aborted", "AbortError"));
              },
              { once: true }
            );
          })
      );
    const queryClient = createQueryClient();
    seedActiveSession(queryClient);
    const { result, sources } = renderLiveTail({ queryClient });

    await act(async () => {
      await vi.waitFor(() => expect(result.current.isError).toBe(true));
      await vi.advanceTimersByTimeAsync(5_000);
      await recoveryStarted.promise;
      expect(fetchSessionTranscript).toHaveBeenCalledTimes(2);
    });

    act(() => {
      sources[0]?.emit(
        "session_stopped",
        {
          agent_name: primarySessionFixture.agent_name,
          content: {},
          id: "session-stopped-during-recovery",
          sequence: 2,
          session_id: SESSION_ID,
          spawn_depth: 0,
          timestamp: "2026-07-07T12:00:00Z",
          turn_id: "turn-terminal",
          type: "session_stopped",
        },
        "2"
      );
    });

    expect(sources[0]?.closed).toBe(true);
    expect(abortedBeforeResolution).toBe(false);
    expect(resolveRecovery).toBeTypeOf("function");

    await act(async () => {
      queryClient.setQueryData(
        sessionKeys.transcript(WORKSPACE_ID, SESSION_ID),
        seededTranscriptData(transcriptPage([]))
      );
      await vi.waitFor(() => expect(result.current.isError).toBe(false));
    });
    expect(
      queryClient.getQueryData<SessionPayload>(sessionKeys.detail(WORKSPACE_ID, SESSION_ID))?.state
    ).toBe("active");

    await act(async () => {
      recoveryResolved = true;
      resolveRecovery?.(transcriptResponse([sessionTranscriptFixture[0]!]));
      await vi.waitFor(() =>
        expect(
          queryClient.getQueryData<SessionPayload>(sessionKeys.detail(WORKSPACE_ID, SESSION_ID))
            ?.state
        ).toBe("stopped")
      );
    });
    expect(result.current.messages).toHaveLength(1);
    expect(abortedBeforeResolution).toBe(false);
  });

  it("Should append older pages and preserve them across a same-fence snapshot", async () => {
    vi.mocked(fetchSessionTranscript)
      .mockResolvedValueOnce(
        transcriptResponse([sessionTranscriptFixture[1]!], {
          firstSequence: 20,
          hasOlder: true,
          nextBeforeSequence: 20,
        })
      )
      .mockResolvedValueOnce(
        transcriptResponse([sessionTranscriptFixture[0]!], { firstSequence: 1 })
      );
    const queryClient = createQueryClient();
    seedActiveSession(queryClient);
    const { result, sources } = renderLiveTail({ queryClient });

    await waitFor(() => expect(result.current.messages).toHaveLength(1));
    act(() => result.current.loadOlder());
    await waitFor(() => expect(result.current.messages).toHaveLength(2));
    expect(fetchSessionTranscript).toHaveBeenNthCalledWith(
      2,
      WORKSPACE_ID,
      SESSION_ID,
      { before_sequence: 20 },
      expect.any(AbortSignal)
    );

    act(() => {
      sources[0]?.emit(
        "transcript_snapshot",
        {
          entries: [
            {
              message: sessionTranscriptFixture[2]!,
              sequence: 30,
              start_sequence: 30,
            },
          ],
          epoch: 1,
          generation: 1,
          has_older: true,
          max_sequence: 30,
          next_before_sequence: 20,
          reset: false,
          session_id: SESSION_ID,
        },
        "30"
      );
    });

    await waitFor(() => expect(result.current.messages).toHaveLength(3));
    expect(result.current.messages.map(message => message.id)).toEqual([
      sessionTranscriptFixture[0]?.id,
      sessionTranscriptFixture[1]?.id,
      sessionTranscriptFixture[2]?.id,
    ]);
    expect(
      queryClient.getQueryData<SessionTranscriptData>(
        sessionKeys.transcript(WORKSPACE_ID, SESSION_ID)
      )?.pages
    ).toHaveLength(2);
  });

  // Invariant (BUG-20260906-promoted-turn-missing-live): a mutation's transcript reread
  // (the detail-prefix invalidation every busy verb settles through) never drops entries
  // the live stream already applied — the refetched head reconciles by start sequence and
  // keeps the stream cursor; only a reread from another epoch/generation replaces the load.
  // Owner: `sessionTranscriptOptions` over the live-tail cache. Boundary IN: REST page +
  // SSE delta; boundary OUT: the thread's messages and the stream cursor.
  it("Should keep live-applied entries when a mutation reread refetches the transcript", async () => {
    vi.mocked(fetchSessionTranscript).mockResolvedValue(
      transcriptResponse([sessionTranscriptFixture[0]!, sessionTranscriptFixture[1]!], {
        firstSequence: 1,
      })
    );
    const queryClient = createQueryClient();
    seedActiveSession(queryClient);
    const { result, sources } = renderLiveTail({ queryClient });
    await waitFor(() => expect(result.current.messages).toHaveLength(2));

    act(() => {
      sources[0]?.emit(
        "transcript_delta",
        {
          cursor: 3,
          entries: [{ message: sessionTranscriptFixture[2]!, sequence: 3, start_sequence: 3 }],
          epoch: 1,
          generation: 1,
          has_more: false,
          max_sequence: 3,
          session_id: SESSION_ID,
        },
        "3"
      );
    });
    await waitFor(() => expect(result.current.messages).toHaveLength(3));

    // The daemon answers the reread from before the delta materialized: the
    // stream already carried entry 3 and will not carry it again.
    await act(async () => {
      await invalidateSessionMutationQueries(queryClient, WORKSPACE_ID, SESSION_ID);
    });
    await waitFor(() => expect(fetchSessionTranscript).toHaveBeenCalledTimes(2));
    expect(result.current.messages.map(message => message.id)).toEqual([
      sessionTranscriptFixture[0]?.id,
      sessionTranscriptFixture[1]?.id,
      sessionTranscriptFixture[2]?.id,
    ]);
    const head = queryClient.getQueryData<SessionTranscriptData>(
      sessionKeys.transcript(WORKSPACE_ID, SESSION_ID)
    )?.pages[0];
    expect(head?.cursor).toBe(3);
    expect(head?.max_sequence).toBe(3);

    // A reread from another generation is a history rewrite and replaces the load.
    vi.mocked(fetchSessionTranscript).mockResolvedValue(
      transcriptResponse([sessionTranscriptFixture[3]!], { firstSequence: 1, generation: 2 })
    );
    await act(async () => {
      await invalidateSessionMutationQueries(queryClient, WORKSPACE_ID, SESSION_ID);
    });
    await waitFor(() =>
      expect(result.current.messages.map(message => message.id)).toEqual([
        sessionTranscriptFixture[3]?.id,
      ])
    );
  });

  it("Should not poll immutable older pages while the healthy SSE stream is open", async () => {
    vi.useFakeTimers();
    vi.mocked(fetchSessionTranscript)
      .mockResolvedValueOnce(
        transcriptResponse([sessionTranscriptFixture[1]!], {
          firstSequence: 20,
          hasOlder: true,
          nextBeforeSequence: 20,
        })
      )
      .mockResolvedValueOnce(
        transcriptResponse([sessionTranscriptFixture[0]!], { firstSequence: 1 })
      );
    const queryClient = createQueryClient();
    seedActiveSession(queryClient);
    const { result } = renderLiveTail({ queryClient });

    await act(async () => {
      await vi.waitFor(() => expect(result.current.messages).toHaveLength(1));
      result.current.loadOlder();
      await vi.waitFor(() => expect(result.current.messages).toHaveLength(2));
    });
    vi.mocked(fetchSessionTranscript).mockClear();

    await act(async () => vi.advanceTimersByTimeAsync(20_000));

    expect(fetchSessionTranscript).not.toHaveBeenCalled();
    expect(result.current.messages).toHaveLength(2);
  });

  // Invariant: the live edge owns transcript freshness, while explicit invalidation and a
  // disconnected observer still reread every retained page. Owner: transcript query policy;
  // canonical suite: useSessionLiveTail (real Query observers, adapter-boundary I/O mocks).
  it("Should reuse live transcript pages on focus and mount but reread after disconnect", async () => {
    const queryClient = createQueryClient();
    seedActiveSession(queryClient);
    const key = sessionKeys.transcript(WORKSPACE_ID, SESSION_ID);
    const head = transcriptPage([sessionTranscriptFixture[1]!], {
      firstSequence: 20,
      hasOlder: true,
      nextBeforeSequence: 20,
    });
    const older = transcriptPage([sessionTranscriptFixture[0]!]);
    queryClient.setQueryData(key, seededTranscriptData(head, older));
    vi.mocked(fetchSessionTranscript).mockImplementation(async (_workspace, _id, params) =>
      params?.before_sequence === 20 ? older : head
    );
    const { result, sources } = renderLiveTail({ queryClient });
    await waitFor(() => expect(result.current.messages).toHaveLength(2));
    act(() =>
      sources[0]?.emit("transcript_delta", {
        cursor: 20,
        entries: [],
        epoch: 1,
        generation: 1,
        has_more: false,
        max_sequence: 20,
        session_id: SESSION_ID,
      })
    );
    await waitFor(() => expect(isSessionStreamLive(SESSION_ID)).toBe(true));
    const expireTranscript = () => {
      queryClient.setQueryData(key, queryClient.getQueryData(key), {
        updatedAt: Date.now() - 20_000,
      });
    };
    await act(async () => {
      expireTranscript();
      focusManager.setFocused(false);
      focusManager.setFocused(true);
    });
    expect(fetchSessionTranscript).not.toHaveBeenCalled();

    const background = renderLiveTail({ queryClient, enabled: false });
    await waitFor(() => expect(background.result.current.messages).toHaveLength(2));
    expect(fetchSessionTranscript).not.toHaveBeenCalled();

    await act(async () => {
      await queryClient.invalidateQueries({ queryKey: key, exact: true });
    });
    expect(fetchSessionTranscript).toHaveBeenCalledTimes(2);
    expect(result.current.messages.map(message => message.id)).toEqual([
      sessionTranscriptFixture[0]?.id,
      sessionTranscriptFixture[1]?.id,
    ]);

    act(() => sources[0]?.onerror?.(new Event("error")));
    await waitFor(() => expect(isSessionStreamLive(SESSION_ID)).toBe(false));
    await act(async () => {
      expireTranscript();
      focusManager.setFocused(false);
      focusManager.setFocused(true);
    });
    await waitFor(() => expect(fetchSessionTranscript).toHaveBeenCalledTimes(4));
    expect(result.current.messages).toHaveLength(2);
    background.unmount();
  });

  it("Should replace every loaded page only for an explicit reset snapshot", async () => {
    vi.useFakeTimers();
    const queryClient = createQueryClient();
    seedActiveSession(queryClient);
    queryClient.setQueryData(
      sessionKeys.transcript(WORKSPACE_ID, SESSION_ID),
      seededTranscriptData(
        transcriptPage([sessionTranscriptFixture[1]!], {
          firstSequence: 20,
          hasOlder: true,
          nextBeforeSequence: 20,
        }),
        transcriptPage([sessionTranscriptFixture[0]!], { firstSequence: 1 })
      )
    );
    const { result, sources, waitForSource } = renderLiveTail({ queryClient });
    await act(async () => {
      await waitForSource(1);
      expect(sources).toHaveLength(1);
    });

    act(() => {
      sources[0]?.emit(
        "transcript_snapshot",
        {
          entries: [
            {
              message: sessionTranscriptFixture[2]!,
              sequence: 5,
              start_sequence: 5,
            },
          ],
          epoch: 2,
          generation: 1,
          has_older: false,
          max_sequence: 5,
          reason: "epoch_mismatch",
          reset: true,
          session_id: SESSION_ID,
        },
        "5"
      );
    });
    await act(async () => {
      await vi.waitFor(() =>
        expect(result.current.messages.map(message => message.id)).toEqual([
          sessionTranscriptFixture[2]?.id,
        ])
      );
    });

    expect(
      queryClient.getQueryData<SessionTranscriptData>(
        sessionKeys.transcript(WORKSPACE_ID, SESSION_ID)
      )?.pages
    ).toHaveLength(1);
    act(() => sources[0]?.onerror?.(new Event("error")));
    await act(async () => vi.advanceTimersByTimeAsync(250));
    expect(sources[1]?.url).toBe(`${STREAM_URL}&after_sequence=5&epoch=2&generation=1`);
  });

  it("Should retain the full base and apply dependent part patches from one batch", async () => {
    vi.mocked(fetchSessionTranscript).mockResolvedValue(
      transcriptResponse([textMessage("turn", "old")])
    );
    const { result, sources, waitForSource } = renderLiveTail();
    await waitFor(() => expect(result.current.messages).toHaveLength(1));
    await waitForSource(1);
    act(() => {
      for (const [i, text] of ["first", " second", " third"].entries()) {
        const sequence = i + 2;
        sources[0]?.emit(
          "transcript_delta",
          {
            entries: [
              {
                sequence,
                start_sequence: 1,
                message: textMessage("turn", text),
                ...(i
                  ? {
                      parts_patch: {
                        base_sequence: sequence - 1,
                        base_count: 1,
                        part_count: 1,
                        indexes: [0],
                      },
                    }
                  : {}),
              },
            ],
            cursor: sequence,
            session_id: SESSION_ID,
            max_sequence: sequence,
            has_more: false,
            epoch: 1,
            generation: 1,
          },
          String(sequence)
        );
      }
    });
    await waitFor(() =>
      expect(result.current.messages[0]?.content).toMatchObject([{ text: "first second third" }])
    );
  });

  it("Should read only the tail for its patch and still resolve a patch to an earlier turn", () => {
    const page = transcriptPage(
      Array.from({ length: 200 }, (_, index) => textMessage("turn-" + index, "start"))
    );
    const data = seededTranscriptData(page);
    const patch = (index: number) => ({
      start_sequence: index + 1,
      sequence: 201,
      parts_patch: { base_sequence: index + 1, base_count: 1, part_count: 1, indexes: [0] },
      message: textMessage("turn-" + index, " end"),
    });
    const first = page.entries[0]!;
    const readFirst = vi.fn(() => first);
    Object.defineProperty(page.entries, 0, { get: readFirst });
    const tail = expandTranscriptPatches(data, [patch(199)]);
    expect(tail?.[0]?.message.parts).toEqual([{ type: "text", text: "start end" }]);
    expect(readFirst).not.toHaveBeenCalled();
    const mixed = expandTranscriptPatches(data, [patch(0), patch(199)]);
    expect(mixed?.map(entry => entry.message.id)).toEqual(["turn-0", "turn-199"]);
    expect(mixed?.[0]?.message.parts).toEqual([{ type: "text", text: "start end" }]);
    expect(first.message.parts).toEqual([{ type: "text", text: "start" }]);
  });

  it("Should reconnect from the undamaged cursor when a patch base is absent", async () => {
    vi.useFakeTimers();
    vi.mocked(fetchSessionTranscript).mockResolvedValue(
      transcriptResponse([textMessage("turn", "first")])
    );
    const { result, sources } = renderLiveTail();
    await act(async () => {
      await vi.waitFor(() => expect(result.current.messages).toHaveLength(1));
    });
    act(() =>
      sources[0]?.emit(
        "transcript_delta",
        {
          entries: [
            {
              sequence: 3,
              start_sequence: 1,
              message: textMessage("turn", " third"),
              parts_patch: { base_sequence: 2, base_count: 1, part_count: 1, indexes: [0] },
            },
          ],
          cursor: 3,
          session_id: SESSION_ID,
          max_sequence: 3,
          has_more: false,
          epoch: 1,
          generation: 1,
        },
        "3"
      )
    );
    await act(async () => vi.advanceTimersByTimeAsync(16));
    await act(async () => vi.advanceTimersByTimeAsync(250));
    expect(result.current.messages[0]?.content).toMatchObject([{ text: "first" }]);
    expect(sources[1]?.url).toBe(`${STREAM_URL}&after_sequence=1&epoch=1&generation=1`);
  });

  it("Should order and deduplicate delta batches by stable start sequence", async () => {
    vi.mocked(fetchSessionTranscript).mockResolvedValue(
      transcriptResponse([sessionTranscriptFixture[0]!, sessionTranscriptFixture[1]!], {
        firstSequence: 4,
      })
    );
    const revisedSecond = {
      ...sessionTranscriptFixture[1]!,
      parts: [{ type: "text", text: "Revised launch summary.", state: "done" }],
    } as SessionMessage;
    const { result, sources } = renderLiveTail();
    await waitFor(() => expect(result.current.messages).toHaveLength(2));

    act(() => {
      sources[0]?.emit(
        "transcript_delta",
        {
          cursor: 8,
          entries: [
            { message: sessionTranscriptFixture[2]!, sequence: 7, start_sequence: 7 },
            { message: revisedSecond, sequence: 8, start_sequence: 5 },
          ],
          epoch: 1,
          generation: 1,
          has_more: false,
          max_sequence: 8,
          session_id: SESSION_ID,
        },
        "8"
      );
    });

    await waitFor(() => expect(result.current.messages).toHaveLength(3));
    expect(result.current.messages.map(message => message.id)).toEqual([
      sessionTranscriptFixture[0]?.id,
      sessionTranscriptFixture[1]?.id,
      sessionTranscriptFixture[2]?.id,
    ]);
    expect(JSON.stringify(result.current.messages[1])).toContain("Revised launch summary");
  });

  it("Should reconcile and reconnect when transcript intake outruns ordered application", async () => {
    const queryClient = createQueryClient();
    seedActiveSession(queryClient);
    const { result, sources, waitForSource } = renderLiveTail({ queryClient });
    await waitFor(() => expect(result.current.status).toBe("success"));
    await waitForSource(1);
    expect(sources).toHaveLength(1);

    vi.mocked(fetchSessionTranscript).mockClear();
    vi.mocked(fetchSessionTranscript).mockResolvedValue(
      transcriptResponse([textMessage("reconciled", "Authoritative tail")], {
        firstSequence: 300,
      })
    );

    act(() => {
      for (let sequence = 1; sequence <= 256; sequence += 1) {
        sources[0]?.emit(
          "transcript_delta",
          {
            cursor: sequence,
            entries: [],
            epoch: 1,
            generation: 1,
            has_more: false,
            max_sequence: sequence,
            session_id: SESSION_ID,
          },
          String(sequence)
        );
      }
    });

    await waitFor(() => expect(sources[0]?.closed).toBe(true));
    await waitFor(() => expect(fetchSessionTranscript).toHaveBeenCalledTimes(1));
    await waitForSource(2);
    expect(sources).toHaveLength(2);
    expect(sources[1]?.url).toBe(`${STREAM_URL}&after_sequence=300&epoch=1&generation=1`);
    await waitFor(() => expect(result.current.messages[0]?.id).toBe("reconciled"));
  });

  it("Should keep every page bounded while rolling live overflow into loaded history", async () => {
    const messages = Array.from({ length: 6 }, (_, index) =>
      textMessage(`bounded-${index + 1}`, `Bounded message ${index + 1}`)
    );
    const queryClient = createQueryClient();
    seedActiveSession(queryClient);
    queryClient.setQueryData(
      sessionKeys.transcript(WORKSPACE_ID, SESSION_ID),
      seededTranscriptData(
        transcriptPage(messages.slice(2, 4), {
          firstSequence: 3,
          hasOlder: true,
          nextBeforeSequence: 3,
          limit: 2,
        }),
        transcriptPage(messages.slice(0, 2), { firstSequence: 1, limit: 2 })
      )
    );
    const { result, sources } = renderLiveTail({ queryClient });
    await waitFor(() => expect(result.current.messages).toHaveLength(4));

    act(() => {
      sources[0]?.emit(
        "transcript_delta",
        {
          cursor: 6,
          entries: [
            { message: messages[4]!, sequence: 5, start_sequence: 5 },
            { message: messages[5]!, sequence: 6, start_sequence: 6 },
          ],
          epoch: 1,
          generation: 1,
          has_more: false,
          max_sequence: 6,
          session_id: SESSION_ID,
        },
        "6"
      );
    });
    await waitFor(() => expect(result.current.messages).toHaveLength(6));

    let data = queryClient.getQueryData<SessionTranscriptData>(
      sessionKeys.transcript(WORKSPACE_ID, SESSION_ID)
    );
    expect(data?.pages.map(page => page.entries.length)).toEqual([2, 2, 2]);
    expect(data?.pages[0]?.cursor).toBe(6);
    expect(result.current.messages.map(message => message.id)).toEqual(
      messages.map(message => message.id)
    );

    const revisedFourth = textMessage("bounded-4", "Bounded message 4 revised");
    act(() => {
      sources[0]?.emit(
        "transcript_delta",
        {
          cursor: 8,
          entries: [{ message: revisedFourth, sequence: 8, start_sequence: 4 }],
          epoch: 1,
          generation: 1,
          has_more: false,
          max_sequence: 8,
          session_id: SESSION_ID,
        },
        "8"
      );
    });
    await waitFor(() =>
      expect(JSON.stringify(result.current.messages)).toContain("Bounded message 4 revised")
    );

    data = queryClient.getQueryData<SessionTranscriptData>(
      sessionKeys.transcript(WORKSPACE_ID, SESSION_ID)
    );
    expect(data?.pages.every(page => page.entries.length <= page.limit)).toBe(true);
    expect(data?.pages[0]?.cursor).toBe(8);
    expect(result.current.messages).toHaveLength(6);
  });

  it("Should keep every loaded message object when a live entry rolls the page boundaries", async () => {
    const messages = Array.from({ length: 5 }, (_, index) =>
      textMessage(`rolled-${index + 1}`, `Rolled message ${index + 1}`)
    );
    const queryClient = createQueryClient();
    seedActiveSession(queryClient);
    queryClient.setQueryData(
      sessionKeys.transcript(WORKSPACE_ID, SESSION_ID),
      seededTranscriptData(
        transcriptPage(messages.slice(2, 4), {
          firstSequence: 3,
          hasOlder: true,
          nextBeforeSequence: 3,
          limit: 2,
        }),
        transcriptPage(messages.slice(0, 2), { firstSequence: 1, limit: 2 })
      )
    );
    const { result, sources } = renderLiveTail({ queryClient });
    await waitFor(() => expect(result.current.messages).toHaveLength(4));
    const loaded = [...result.current.messages];

    // The first tool call of a turn opens its entry: the full head passes its
    // oldest entry on, and every full page shifts by one.
    act(() => {
      sources[0]?.emit(
        "transcript_delta",
        {
          cursor: 5,
          entries: [{ message: messages[4]!, sequence: 5, start_sequence: 5 }],
          epoch: 1,
          generation: 1,
          has_more: false,
          max_sequence: 5,
          session_id: SESSION_ID,
        },
        "5"
      );
    });
    await waitFor(() => expect(result.current.messages).toHaveLength(5));

    const data = queryClient.getQueryData<SessionTranscriptData>(
      sessionKeys.transcript(WORKSPACE_ID, SESSION_ID)
    );
    expect(data?.pages.map(page => page.entries.length)).toEqual([2, 2, 1]);
    loaded.forEach((message, index) => {
      expect(result.current.messages[index]).toBe(message);
    });

    // Later tool calls update that entry in place: only it gets a new object.
    const appended = result.current.messages[4];
    act(() => {
      sources[0]?.emit(
        "transcript_delta",
        {
          cursor: 6,
          entries: [
            {
              message: textMessage("rolled-5", "Rolled message 5 revised"),
              sequence: 6,
              start_sequence: 5,
            },
          ],
          epoch: 1,
          generation: 1,
          has_more: false,
          max_sequence: 6,
          session_id: SESSION_ID,
        },
        "6"
      );
    });
    await waitFor(() => expect(result.current.messages[4]).not.toBe(appended));
    loaded.forEach((message, index) => {
      expect(result.current.messages[index]).toBe(message);
    });
  });

  it("Should advance the cache cursor for an empty delta and reconnect from cache fences", async () => {
    vi.useFakeTimers();
    const queryClient = createQueryClient();
    seedActiveSession(queryClient);
    const { result, sources } = renderLiveTail({ queryClient });
    await act(async () => {
      await vi.waitFor(() => expect(result.current.status).toBe("success"));
    });

    act(() => {
      sources[0]?.emit(
        "transcript_delta",
        {
          cursor: 12,
          entries: [],
          epoch: 1,
          generation: 1,
          has_more: false,
          max_sequence: 12,
          session_id: SESSION_ID,
        },
        "12"
      );
    });
    await act(async () => {
      await vi.waitFor(() => {
        const data = queryClient.getQueryData<SessionTranscriptData>(
          sessionKeys.transcript(WORKSPACE_ID, SESSION_ID)
        );
        expect(data?.pages[0]?.cursor).toBe(12);
      });
    });

    act(() => sources[0]?.onerror?.(new Event("error")));
    await act(async () => vi.advanceTimersByTimeAsync(250));
    expect(sources[1]?.url).toBe(`${STREAM_URL}&after_sequence=12&epoch=1&generation=1`);
  });

  it("Should read an externally advanced cache cursor when reconnecting", async () => {
    vi.useFakeTimers();
    const queryClient = createQueryClient();
    seedActiveSession(queryClient);
    queryClient.setQueryData(
      sessionKeys.transcript(WORKSPACE_ID, SESSION_ID),
      seededTranscriptData(transcriptPage([], { epoch: 4, generation: 7 }))
    );
    const { sources, waitForSource } = renderLiveTail({ queryClient });
    await act(async () => {
      await waitForSource(1);
      expect(sources).toHaveLength(1);
    });
    queryClient.setQueryData<SessionTranscriptData>(
      sessionKeys.transcript(WORKSPACE_ID, SESSION_ID),
      existing => {
        const head = existing?.pages[0];
        return existing && head
          ? { ...existing, pages: [{ ...head, cursor: 44 }, ...existing.pages.slice(1)] }
          : existing;
      }
    );

    act(() => sources[0]?.onerror?.(new Event("error")));
    await act(async () => vi.advanceTimersByTimeAsync(250));
    expect(sources[1]?.url).toBe(`${STREAM_URL}&after_sequence=44&epoch=4&generation=7`);
  });

  it("Should invalidate Goal without advancing the transcript cursor or replacing pages", async () => {
    vi.useFakeTimers();
    const queryClient = createQueryClient();
    seedActiveSession(queryClient);
    const transcriptKey = sessionKeys.transcript(WORKSPACE_ID, SESSION_ID);
    const goalKey = sessionKeys.goal(WORKSPACE_ID, SESSION_ID);
    queryClient.setQueryData(
      transcriptKey,
      seededTranscriptData(
        transcriptPage([textMessage("tail-3", "Tail 3"), textMessage("tail-4", "Tail 4")], {
          firstSequence: 3,
          hasOlder: true,
          limit: 2,
          nextBeforeSequence: 3,
        }),
        transcriptPage([textMessage("older-1", "Older 1"), textMessage("older-2", "Older 2")], {
          firstSequence: 1,
          limit: 2,
        })
      )
    );
    queryClient.setQueryData(goalKey, null);

    const { result, sources } = renderLiveTail({ queryClient });
    await act(async () => {
      await vi.waitFor(() => {
        expect(sources).toHaveLength(1);
        expect(result.current.status).toBe("success");
      });
    });

    const transcriptBefore = queryClient.getQueryData<SessionTranscriptData>(transcriptKey);
    const invalidateQueries = vi.spyOn(queryClient, "invalidateQueries");

    act(() => {
      sources[0]?.emit(
        "goal_snapshot_changed",
        {
          bound_session_id: SESSION_ID,
          cause: "status",
          revision: 7,
          run_id: "run-goal-1",
          session_id: SESSION_ID,
        },
        "99"
      );
    });

    expect(invalidateQueries).toHaveBeenCalledWith({
      queryKey: goalKey,
      exact: true,
    });
    expect(queryClient.getQueryData<SessionTranscriptData>(transcriptKey)).toBe(transcriptBefore);
    expect(
      transcriptBefore?.pages.map(page => page.entries.map(entry => entry.start_sequence))
    ).toEqual([
      [3, 4],
      [1, 2],
    ]);

    act(() => sources[0]?.onerror?.(new Event("error")));
    await act(async () => vi.advanceTimersByTimeAsync(250));

    expect(sources[1]?.url).toBe(`${STREAM_URL}&after_sequence=4&epoch=1&generation=1`);
  });

  // UT-W01 (stream half): both roster events are registered explicitly (L-017) and write the
  // client-held roster; a reconnect holds rows stale until the next snapshot.
  it("Should feed the subagent roster from the stream and hold it stale from loss to resync", async () => {
    vi.useFakeTimers();
    const queryClient = createQueryClient();
    seedActiveSession(queryClient);
    const rosterKey = sessionKeys.subagentRoster(WORKSPACE_ID, SESSION_ID);
    queryClient.setQueryData<SubagentRoster>(rosterKey, { rows: [], staleIds: new Set() });
    const { result, sources } = renderLiveTail({ queryClient });
    await act(async () => {
      await vi.waitFor(() => expect(result.current.status).toBe("success"));
    });
    expect(queryClient.getQueryData<SubagentRoster>(rosterKey)?.snapshotPending).toBe(true);
    const subagent = {
      subagent_id: "sub-1",
      workspace_id: WORKSPACE_ID,
      parent_session_id: SESSION_ID,
      parent_turn_id: "turn-1",
      child_session_id: "sess-child",
      origin: "delegated",
      provider_tool_call_id: null,
      title: "Audit webhooks",
      role: "general",
      status: "running",
      work_state: "working",
      runtime: { agent: "codex", provider: "codex", model: "", reasoning_effort: "", speed: "" },
      depth: 1,
      progress: "",
      result: null,
      result_preview: "",
      result_truncated: false,
      error: null,
      wait_timed_out: false,
      archived_at: null,
      delivery: "none",
      started_at: "2026-10-08T21:00:00.000Z",
      settled_at: null,
      updated_at: "2026-10-08T21:00:01.000Z",
    };

    act(() => {
      sources[0]?.emit("subagents_snapshot", {
        session_id: SESSION_ID,
        subagents: [{ ...subagent, status: "queued", child_session_id: null }],
      });
    });
    expect(queryClient.getQueryData<SubagentRoster>(rosterKey)).toMatchObject({
      rows: [{ id: "sub-1", status: "queued", child_session_id: null }],
    });

    act(() => {
      sources[0]?.emit("subagent_updated", {
        session_id: SESSION_ID,
        subagent: { ...subagent, progress: "Reading", updated_at: "2026-10-08T21:00:05.000Z" },
      });
    });
    expect(queryClient.getQueryData<SubagentRoster>(rosterKey)).toMatchObject({
      rows: [
        { id: "sub-1", status: "running", child_session_id: "sess-child", progress: "Reading" },
      ],
      staleIds: new Set(),
    });

    // Stale the moment the stream drops, before any reconnect (m19).
    act(() => sources[0]?.onerror?.(new Event("error")));
    expect(sources).toHaveLength(1);
    expect(queryClient.getQueryData<SubagentRoster>(rosterKey)?.staleIds).toEqual(
      new Set(["sub-1"])
    );
    await act(async () => vi.advanceTimersByTimeAsync(250));
    expect(sources).toHaveLength(2);
    act(() => {
      sources[1]?.emit("subagents_snapshot", { session_id: SESSION_ID, subagents: [subagent] });
    });
    expect(queryClient.getQueryData<SubagentRoster>(rosterKey)?.staleIds.size).toBe(0);
    expect(queryClient.getQueryData<SubagentRoster>(rosterKey)?.snapshotPending).not.toBe(true);
    act(() => sources[1]?.emit("subagents_snapshot", { session_id: SESSION_ID, subagents: [] }));
    act(() => sources[1]?.onerror?.(new Event("error")));
    expect(queryClient.getQueryData<SubagentRoster>(rosterKey)).toMatchObject({
      rows: [],
      snapshotPending: true,
    });
    await act(async () => vi.advanceTimersByTimeAsync(500));
    expect(sources).toHaveLength(3);
    act(() => sources[2]!.emit("subagents_snapshot", { session_id: SESSION_ID, subagents: [] }));
    expect(queryClient.getQueryData<SubagentRoster>(rosterKey)?.snapshotPending).not.toBe(true);
  });

  // Invariant: `subagent_removed` drops exactly its row from the stream-owned roster and
  // rereads the branch/list; a frame naming another session leaves this roster untouched.
  // Owning layer: session live-tail stream orchestration; canonical suite: this hook's suite.
  it("Should drop a removed subagent row and ignore another session's removal", () => {
    const queryClient = createQueryClient();
    seedActiveSession(queryClient);
    const rosterKey = sessionKeys.subagentRoster(WORKSPACE_ID, SESSION_ID);
    const invalidateQueries = vi.spyOn(queryClient, "invalidateQueries");
    const { sources } = renderLiveTail({ queryClient });
    const row = (id: string, title: string) =>
      ({
        subagent_id: id,
        parent_session_id: SESSION_ID,
        child_session_id: `child-${id}`,
        origin: "delegated",
        title,
        role: "",
        status: "running",
        work_state: "working",
        progress: "",
        result: null,
        result_preview: "",
        result_truncated: false,
        error: null,
        runtime: {},
        depth: 1,
        started_at: "2026-10-08T21:00:00.000Z",
        settled_at: null,
        created_at: "2026-10-08T21:00:00.000Z",
        updated_at: "2026-10-08T21:00:01.000Z",
        delivery: "none",
      }) as never;

    act(() => {
      sources[0]?.emit("subagents_snapshot", {
        session_id: SESSION_ID,
        subagents: [row("sub-1", "Audit webhooks"), row("sub-2", "Read schema")],
      });
    });
    expect(queryClient.getQueryData<SubagentRoster>(rosterKey)?.rows.map(item => item.id)).toEqual([
      "sub-1",
      "sub-2",
    ]);

    act(() => {
      sources[0]?.emit("subagent_removed", { session_id: "sess-other", subagent_id: "sub-1" });
    });
    expect(queryClient.getQueryData<SubagentRoster>(rosterKey)?.rows).toHaveLength(2);

    act(() => {
      sources[0]?.emit("subagent_removed", { session_id: SESSION_ID, subagent_id: "sub-1" });
    });
    const removed = queryClient.getQueryData<SubagentRoster>(rosterKey);
    expect(removed?.rows.map(item => item.id)).toEqual(["sub-2"]);
    expect(removed?.staleIds.size).toBe(0);
    expect(invalidateQueries).toHaveBeenCalledWith({
      queryKey: sessionKeys.subagentBranch(WORKSPACE_ID, SESSION_ID),
      exact: true,
    });
    expect(invalidateQueries).toHaveBeenCalledWith({
      queryKey: sessionKeys.subagents(WORKSPACE_ID, SESSION_ID),
      exact: true,
    });
  });

  it("Should wake only the exact session command projection", async () => {
    const queryClient = createQueryClient();
    seedActiveSession(queryClient);
    const transcriptKey = sessionKeys.transcript(WORKSPACE_ID, SESSION_ID);
    const commandsKey = sessionKeys.commands(WORKSPACE_ID, SESSION_ID);
    const otherWorkspaceCommandsKey = sessionKeys.commands("ws_other", SESSION_ID);
    const otherSessionCommandsKey = sessionKeys.commands(WORKSPACE_ID, "sess_other");
    queryClient.setQueryData(
      transcriptKey,
      seededTranscriptData(transcriptPage([textMessage("tail-1", "Tail")]))
    );
    queryClient.setQueryData(commandsKey, { commands: [], revision: "before" });
    queryClient.setQueryData(otherWorkspaceCommandsKey, {
      commands: [],
      revision: "other-workspace",
    });
    queryClient.setQueryData(otherSessionCommandsKey, {
      commands: [],
      revision: "other-session",
    });
    const transcriptBefore = queryClient.getQueryData<SessionTranscriptData>(transcriptKey);
    const { sources, waitForSource } = renderLiveTail({ queryClient });
    await act(async () => {
      await waitForSource(1);
      expect(sources).toHaveLength(1);
    });
    const invalidateQueries = vi.spyOn(queryClient, "invalidateQueries");

    act(() => {
      sources[0]?.emit(
        "session_commands_changed",
        { session_id: SESSION_ID, revision: "after" },
        ""
      );
    });

    expect(invalidateQueries).toHaveBeenCalledWith({ queryKey: commandsKey, exact: true });
    expect(invalidateQueries).not.toHaveBeenCalledWith({
      queryKey: otherWorkspaceCommandsKey,
      exact: true,
    });
    expect(invalidateQueries).not.toHaveBeenCalledWith({
      queryKey: otherSessionCommandsKey,
      exact: true,
    });
    expect(queryClient.getQueryData<SessionTranscriptData>(transcriptKey)).toBe(transcriptBefore);
  });

  it("Should wake the exact clarifications projection on a clarify transcript delta", async () => {
    vi.mocked(fetchSessionTranscript).mockResolvedValue(
      transcriptResponse([textMessage("m1", "hi")])
    );
    const { result, sources, queryClient } = renderLiveTail();
    await waitFor(() => expect(result.current.messages).toHaveLength(1));

    const invalidateQueries = vi.spyOn(queryClient, "invalidateQueries");
    act(() => {
      sources[0]?.emit("transcript_delta", clarifyDeltaFrame(clarifyMessage("clarify-1")), "2");
    });

    expect(invalidateQueries).toHaveBeenCalledWith({
      queryKey: sessionKeys.clarifications(WORKSPACE_ID, SESSION_ID),
      exact: true,
    });
  });

  it("Should not wake the clarifications projection on an ordinary transcript delta", async () => {
    vi.mocked(fetchSessionTranscript).mockResolvedValue(
      transcriptResponse([textMessage("m1", "hi")])
    );
    const { result, sources, queryClient } = renderLiveTail();
    await waitFor(() => expect(result.current.messages).toHaveLength(1));

    const inputKey = sessionKeys.inputQueue(WORKSPACE_ID, SESSION_ID);
    queryClient.setQueryData(inputKey, { inputs: [] });
    const invalidateQueries = vi.spyOn(queryClient, "invalidateQueries");
    act(() => {
      sources[0]?.emit(
        "transcript_delta",
        clarifyDeltaFrame(textMessage("m2", "plain answer")),
        "2"
      );
    });

    expect(invalidateQueries).not.toHaveBeenCalledWith({
      queryKey: sessionKeys.clarifications(WORKSPACE_ID, SESSION_ID),
      exact: true,
    });
    await waitFor(() => expect(queryClient.getQueryState(inputKey)?.isInvalidated).toBe(true));
  });

  // Invariant: an event wakes its reader once. A delta carries the complete running turn, so each
  // later frame of the turn has the same event, and each wake restarts the read.
  it("Should reread the session's MCP servers once for each new event of a turn", async () => {
    vi.mocked(fetchSessionTranscript).mockResolvedValue(
      transcriptResponse([textMessage("m1", "hi")])
    );
    const { result, sources, queryClient, waitForSource } = renderLiveTail();
    await waitFor(() => expect(result.current.messages).toHaveLength(1));
    let release!: () => void;
    const firstRead = new Promise<void>(resolve => {
      release = resolve;
    });
    const aborted = vi.fn();
    const read = vi.fn(async ({ signal }: { signal: AbortSignal }) => {
      signal.addEventListener("abort", aborted, { once: true });
      await firstRead;
      return "servers";
    });
    const observer = new QueryObserver(queryClient, {
      queryKey: sessionKeys.mcp(WORKSPACE_ID, SESSION_ID),
      queryFn: read,
      initialData: "cached",
      staleTime: Infinity,
    });
    const unsubscribe = observer.subscribe(() => undefined);
    const emitTurn = (
      source: FakeSessionEventSource | undefined,
      sequence: number,
      changedAt: readonly string[]
    ) => {
      const events = changedAt.map(timestamp => ({
        type: "data-compozy-event",
        data: { type: "session.mcp_changed", turn_id: "turn-2", timestamp },
      }));
      const message = {
        id: "turn-2",
        role: "assistant",
        parts: [...events, { type: "text", text: `Answer ${sequence}` }],
      } as unknown as SessionMessage;
      act(() =>
        source?.emit(
          "transcript_delta",
          {
            ...clarifyDeltaFrame(message),
            cursor: sequence,
            entries: [{ message, sequence, start_sequence: 2 }],
            max_sequence: sequence,
          },
          String(sequence)
        )
      );
    };
    const first = "2026-07-07T12:00:01Z";
    const second = "2026-07-07T12:00:05Z";
    const third = "2026-07-07T12:00:09Z";

    emitTurn(sources[0], 2, [first]);
    await waitFor(() => expect(read).toHaveBeenCalledTimes(1));
    emitTurn(sources[0], 3, [first]);
    await waitFor(() =>
      expect(JSON.stringify(result.current.messages.at(-1))).toContain("Answer 3")
    );
    expect(read).toHaveBeenCalledTimes(1);
    expect(aborted).not.toHaveBeenCalled();
    release();
    await waitFor(() => expect(observer.getCurrentResult().isFetching).toBe(false));
    emitTurn(sources[0], 4, [first, second]);
    await waitFor(() => expect(read).toHaveBeenCalledTimes(2));

    // A reconnect sends the running turn again.
    act(() => sources[0]?.onerror?.(new Event("error")));
    await act(async () => waitForSource(2));
    emitTurn(sources[1], 5, [first, second]);
    emitTurn(sources[1], 6, [first, second, third]);
    await waitFor(() => expect(read).toHaveBeenCalledTimes(3));
    await waitFor(() =>
      expect(JSON.stringify(result.current.messages.at(-1))).toContain("Answer 6")
    );
    expect(read).toHaveBeenCalledTimes(3);
    unsubscribe();
  });

  it.each(["upserted", "deleted"])(
    "Should reconcile the User catalog on a workspace-less %s wake",
    kind => {
      const queryClient = createQueryClient();
      const userKey = [...sessionKeys.workspaceLists("@user"), { profile: "default" }];
      const aggregateKey = [...sessionKeys.workspaceLists(""), { profile: "default" }];
      const projectKey = [...sessionKeys.workspaceLists(WORKSPACE_ID), { profile: "default" }];
      for (const key of [userKey, aggregateKey, projectKey])
        queryClient.setQueryData(key, { sessions: [] });
      const reconciler = createCatalogReconciler(queryClient);
      try {
        reconciler.wake("", { workspace_id: "", profile_name: "default", kind });
        expect(queryClient.getQueryState(userKey)?.isInvalidated).toBe(true);
        expect(queryClient.getQueryState(aggregateKey)?.isInvalidated).toBe(true);
        expect(queryClient.getQueryState(projectKey)?.isInvalidated).toBe(false);
      } finally {
        reconciler.close();
        queryClient.clear();
      }
    }
  );

  it.each([
    ["window", false],
    ["board-drawer", false],
  ] as const)(
    "Should bound catalog rereads to the freshness window in a %s",
    async (presentation, everyBurst) => {
      vi.mocked(fetchSessionTranscript).mockResolvedValue(
        transcriptResponse([textMessage("m1", "hi")])
      );
      const { result, sources, queryClient } = renderLiveTail({ presentation });
      await waitFor(() => expect(result.current.messages).toHaveLength(1));
      const inputKey = sessionKeys.inputQueue(WORKSPACE_ID, SESSION_ID);
      const boardKey = [...sessionKeys.workspaceLists(WORKSPACE_ID), "board", {}];
      const burst = async (sequence: number) => {
        queryClient.setQueryData(inputKey, { inputs: [] });
        queryClient.setQueryData(boardKey, { pages: [] });
        act(() => {
          sources[0]?.emit(
            "transcript_delta",
            {
              ...clarifyDeltaFrame(textMessage(`m${sequence}`, "more")),
              cursor: sequence,
              entries: [
                {
                  message: textMessage(`m${sequence}`, "more"),
                  sequence,
                  start_sequence: sequence,
                },
              ],
              max_sequence: sequence,
            },
            String(sequence)
          );
        });
        await waitFor(() => expect(queryClient.getQueryState(inputKey)?.isInvalidated).toBe(true));
        return queryClient.getQueryState(boardKey)?.isInvalidated;
      };

      // Both presentations keep catalog work at the shared freshness cadence.
      const now = vi.spyOn(Date, "now");
      now.mockReturnValue(1_000_000);
      expect(await burst(2)).toBe(true);
      expect(await burst(3)).toBe(everyBurst);
      // The live tail does not schedule a trailing catalog read. A quiet board
      // relies on its own periodic reread; a new delta can refresh after the window.
      vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
      now.mockReturnValue(1_000_000 + SESSION_BOARD_DRAWER_CATALOG_REFRESH_MS);
      await act(async () => vi.advanceTimersByTimeAsync(SESSION_BOARD_DRAWER_CATALOG_REFRESH_MS));
      expect(queryClient.getQueryState(boardKey)?.isInvalidated).toBe(false);
      vi.useRealTimers();
      expect(await burst(4)).toBe(true);
      now.mockRestore();
    }
  );

  // The sidebar outlives each tail. Count real observer fetches, since a query can be
  // marked stale yet miss TanStack's second pass over the invalidation predicate.
  describe("catalog refreshes across session switches", () => {
    const page = sessionKeys.catalogPage({ workspace_id: WORKSPACE_ID, profile: "default" });
    const facets = sessionFacetsOptions({ all_workspaces: true, profile: "default" }).queryKey;
    const clients: QueryClient[] = [];
    const subscriptions: Array<() => void> = [];

    afterEach(() => {
      for (const unsubscribe of subscriptions.splice(0)) unsubscribe();
      for (const client of clients.splice(0)) client.clear();
    });

    function clientWithTail() {
      const client = createQueryClient();
      clients.push(client);
      const tail = (session: string, workspace = WORKSPACE_ID, computer?: string) =>
        createSessionLiveQueryInvalidator(
          client,
          workspace,
          session,
          computer,
          SESSION_BOARD_DRAWER_CATALOG_REFRESH_MS
        );
      function observe(queryKey: readonly unknown[]) {
        const read = vi.fn(async () => "fresh");
        const observer = new QueryObserver(client, {
          queryKey,
          queryFn: read,
          initialData: "cached",
          staleTime: Infinity,
        });
        const unsubscribe = observer.subscribe(() => undefined);
        subscriptions.push(unsubscribe);
        return { read, unsubscribe };
      }
      return { client, tail, observe };
    }

    it("Should share each active read until expiry without delaying session or snapshot reads", async () => {
      const now = vi.spyOn(Date, "now").mockReturnValue(10_000);
      const { tail, observe } = clientWithTail();
      const catalog = [page, facets, sessionKeys.folders(WORKSPACE_ID, "default")].map(observe);
      const queue = observe(sessionKeys.inputQueue(WORKSPACE_ID, "second"));
      await tail("first")("delta");
      expect(queue.read).not.toHaveBeenCalled();
      const second = tail("second");
      now.mockReturnValue(10_000 + SESSION_BOARD_DRAWER_CATALOG_REFRESH_MS - 1);
      await second("delta");
      expect(queue.read).toHaveBeenCalledTimes(1);
      for (const { read } of catalog) expect(read).toHaveBeenCalledTimes(1);

      now.mockReturnValue(10_000 + SESSION_BOARD_DRAWER_CATALOG_REFRESH_MS);
      await second("delta");
      for (const { read } of catalog) expect(read).toHaveBeenCalledTimes(2);
      await second();
      await tail("third")("delta");
      for (const { read } of catalog) expect(read).toHaveBeenCalledTimes(3);
      expect(queue.read).toHaveBeenCalledTimes(3);
    });

    it("Should keep new scopes, cache entries and clients independent and still mark inactive reads stale", async () => {
      const { client, tail, observe } = clientWithTail();
      const other = clientWithTail();
      const local = observe(page);
      const aggregate = observe(facets);
      const project = observe(sessionKeys.catalogPage({ workspace_id: "ws_other" }));
      const remote = observe(
        sessionKeys.forComputer("cmp_remote").catalogPage({ workspace_id: WORKSPACE_ID })
      );
      const independent = other.observe(page);
      await tail("first")("delta");
      expect(project.read).not.toHaveBeenCalled();
      expect(remote.read).not.toHaveBeenCalled();
      local.unsubscribe();
      const profile = observe(
        sessionKeys.catalogPage({ workspace_id: WORKSPACE_ID, profile: "marketing" })
      );
      await tail("second")("delta");
      expect(client.getQueryState(page)?.isInvalidated).toBe(true);
      expect(profile.read).toHaveBeenCalledTimes(1);
      client.removeQueries({ queryKey: page, exact: true });
      const replacement = observe(page);
      await tail("first")("delta");
      expect(replacement.read).toHaveBeenCalledTimes(1);
      await tail("second", "ws_other")("delta");
      expect(project.read).toHaveBeenCalledTimes(1);
      expect(aggregate.read).toHaveBeenCalledTimes(1);
      await tail("second", WORKSPACE_ID, "cmp_remote")("delta");
      expect(remote.read).toHaveBeenCalledTimes(1);
      await other.tail("first")("delta");
      expect(independent.read).toHaveBeenCalledTimes(1);
    });

    it.each(["failed", "cancelled"])(
      "Should share a pending read and retry a %s read without refetching healthy siblings",
      async outcome => {
        const { client, tail, observe } = clientWithTail();
        const pending = createDeferred<string>();
        const catalog = observe(page);
        const counts = observe(facets);
        catalog.read.mockReturnValueOnce(pending.promise);
        const first = tail("first");
        const request = first("delta");
        const second = tail("second");
        await second("delta");
        expect(catalog.read).toHaveBeenCalledTimes(1);
        if (outcome === "cancelled") {
          await client.cancelQueries({ queryKey: page, exact: true });
          pending.resolve("discarded");
        } else {
          pending.reject(new Error("catalog unavailable"));
        }
        await request;
        expect(client.getQueryState(page)).toMatchObject({ isInvalidated: true, data: "cached" });
        await first("delta");
        expect(catalog.read).toHaveBeenCalledTimes(1);
        await second("delta");
        expect(catalog.read).toHaveBeenCalledTimes(2);
        expect(client.getQueryData(page)).toBe("fresh");
        expect(counts.read).toHaveBeenCalledTimes(1);
      }
    );
  });

  it("Should reject a mismatched delta and reconnect without replacing history", async () => {
    vi.useFakeTimers();
    vi.mocked(fetchSessionTranscript).mockResolvedValue(
      transcriptResponse([sessionTranscriptFixture[0]!])
    );
    const { result, sources } = renderLiveTail();
    await act(async () => {
      await vi.waitFor(() => expect(result.current.messages).toHaveLength(1));
    });

    act(() => {
      sources[0]?.emit(
        "transcript_delta",
        {
          cursor: 9,
          entries: [{ message: sessionTranscriptFixture[1]!, sequence: 9, start_sequence: 9 }],
          epoch: 1,
          generation: 2,
          has_more: false,
          max_sequence: 9,
          session_id: SESSION_ID,
        },
        "9"
      );
    });
    // One paint applies the queued batch, then the first reconnect delay elapses.
    await act(async () => vi.advanceTimersByTimeAsync(16));
    await act(async () => vi.advanceTimersByTimeAsync(250));

    expect(result.current.messages.map(message => message.id)).toEqual([
      sessionTranscriptFixture[0]?.id,
    ]);
    expect(sources[0]?.closed).toBe(true);
    expect(sources[1]?.url).toBe(`${STREAM_URL}&after_sequence=1&epoch=1&generation=1`);
  });

  it("Should apply frames queued within one paint as one ordered cache write equal to sequential application", async () => {
    vi.mocked(fetchSessionTranscript).mockResolvedValue(
      transcriptResponse([sessionTranscriptFixture[0]!])
    );
    const deltas = [1, 2, 3].map(index => ({
      cursor: index + 1,
      entries: [
        {
          message: textMessage(`batched-${index}`, `Batched message ${index}`),
          sequence: index + 1,
          start_sequence: index + 1,
        },
      ],
      epoch: 1,
      generation: 1,
      has_more: false,
      max_sequence: index + 1,
      session_id: SESSION_ID,
    }));
    const transcriptKey = sessionKeys.transcript(WORKSPACE_ID, SESSION_ID);

    const sequential = renderLiveTail();
    await waitFor(() => expect(sequential.result.current.messages).toHaveLength(1));
    for (const [index, delta] of deltas.entries()) {
      act(() => sequential.sources[0]?.emit("transcript_delta", delta, String(delta.cursor)));
      await waitFor(() => expect(sequential.result.current.messages).toHaveLength(index + 2));
    }

    const batched = renderLiveTail();
    await waitFor(() => expect(batched.result.current.messages).toHaveLength(1));
    const setQueryData = vi.spyOn(batched.queryClient, "setQueryData");
    act(() => {
      for (const delta of deltas) {
        batched.sources[0]?.emit("transcript_delta", delta, String(delta.cursor));
      }
    });
    await waitFor(() => expect(batched.result.current.messages).toHaveLength(4));

    const transcriptWrites = setQueryData.mock.calls.filter(
      ([queryKey]) => JSON.stringify(queryKey) === JSON.stringify(transcriptKey)
    );
    expect(transcriptWrites).toHaveLength(1);
    expect(batched.result.current.messages.map(message => message.id)).toEqual([
      sessionTranscriptFixture[0]?.id,
      "batched-1",
      "batched-2",
      "batched-3",
    ]);
    expect(batched.queryClient.getQueryData(transcriptKey)).toEqual(
      sequential.queryClient.getQueryData(transcriptKey)
    );
    expect(batched.result.current.transport.phase).toBe("live");
  });

  // Invariant: a running turn is one entry that each frame carries complete, so a batch checks
  // one copy of it, not one for each frame. A dropped part is reported once for each check.
  it("Should check only the newest copy of a turn that several queued frames carry", async () => {
    vi.mocked(fetchSessionTranscript).mockResolvedValue(
      transcriptResponse([sessionTranscriptFixture[0]!])
    );
    const warn = vi.spyOn(console, "warn").mockImplementation(() => {});
    const { result, sources, queryClient } = renderLiveTail();
    await waitFor(() => expect(result.current.messages).toHaveLength(1));
    const liveTurn = (sequence: number, text: string) => ({
      cursor: sequence,
      entries: [
        {
          message: {
            id: "live-turn",
            role: "assistant",
            parts: [
              { type: "text", text },
              { type: "text", text: 42 },
            ],
          },
          sequence,
          start_sequence: 2,
        },
      ],
      epoch: 1,
      generation: 1,
      has_more: false,
      max_sequence: sequence,
      session_id: SESSION_ID,
    });

    act(() => {
      sources[0]?.emit("transcript_delta", liveTurn(2, "One"), "2");
      sources[0]?.emit("transcript_delta", liveTurn(3, "One two"), "3");
      sources[0]?.emit("transcript_delta", liveTurn(4, "One two three"), "4");
    });
    await waitFor(() => expect(result.current.messages).toHaveLength(2));

    const checks = warn.mock.calls.filter(
      ([text]) => text === "Dropped an invalid transcript part"
    );
    expect(checks).toHaveLength(1);
    const head = queryClient.getQueryData<SessionTranscriptData>(
      sessionKeys.transcript(WORKSPACE_ID, SESSION_ID)
    )?.pages[0];
    expect(head).toMatchObject({ cursor: 4, max_sequence: 4 });
    expect(head?.entries.at(-1)).toMatchObject({
      message: { id: "live-turn", parts: [{ type: "text", text: "One two three" }] },
      sequence: 4,
      start_sequence: 2,
    });
  });

  it("Should keep the in-order prefix and reconnect from it when a batched frame breaks the fence", async () => {
    vi.useFakeTimers();
    vi.mocked(fetchSessionTranscript).mockResolvedValue(
      transcriptResponse([sessionTranscriptFixture[0]!])
    );
    const { result, sources } = renderLiveTail();
    await act(async () => {
      await vi.waitFor(() => expect(result.current.messages).toHaveLength(1));
    });
    const delta = (sequence: number, generation: number) => ({
      cursor: sequence,
      entries: [
        {
          message: textMessage(`fenced-${sequence}`, `Fenced message ${sequence}`),
          sequence,
          start_sequence: sequence,
        },
      ],
      epoch: 1,
      generation,
      has_more: false,
      max_sequence: sequence,
      session_id: SESSION_ID,
    });

    act(() => {
      sources[0]?.emit("transcript_delta", delta(2, 1), "2");
      sources[0]?.emit("transcript_delta", delta(9, 2), "9");
      sources[0]?.emit("transcript_delta", delta(3, 1), "3");
    });
    await act(async () => vi.advanceTimersByTimeAsync(16));
    await act(async () => vi.advanceTimersByTimeAsync(250));

    expect(result.current.messages.map(message => message.id)).toEqual([
      sessionTranscriptFixture[0]?.id,
      "fenced-2",
    ]);
    expect(sources[0]?.closed).toBe(true);
    expect(sources[1]?.url).toBe(`${STREAM_URL}&after_sequence=2&epoch=1&generation=1`);
  });

  it("Should preserve unchanged ThreadMessage identities across a delta update", async () => {
    vi.mocked(fetchSessionTranscript).mockResolvedValue(
      transcriptResponse([sessionTranscriptFixture[0]!, sessionTranscriptFixture[1]!])
    );
    const { result, rerender, sources } = renderLiveTail();
    await waitFor(() => expect(result.current.messages).toHaveLength(2));
    const unchanged = result.current.messages;
    const first = result.current.messages[0];
    const second = result.current.messages[1];

    rerender();
    expect(result.current.messages).toBe(unchanged);

    act(() => {
      sources[0]?.emit(
        "transcript_delta",
        {
          cursor: 3,
          entries: [{ message: sessionTranscriptFixture[2]!, sequence: 3, start_sequence: 3 }],
          epoch: 1,
          generation: 1,
          has_more: false,
          max_sequence: 3,
          session_id: SESSION_ID,
        },
        "3"
      );
    });
    await waitFor(() => expect(result.current.messages).toHaveLength(3));

    expect(result.current.messages[0]).toBe(first);
    expect(result.current.messages[1]).toBe(second);
  });

  it("Should back off exponentially without refetching on transport errors", async () => {
    vi.useFakeTimers();
    const queryClient = createQueryClient();
    seedActiveSession(queryClient);
    const { result, sources } = renderLiveTail({ queryClient });
    await act(async () => {
      await vi.waitFor(() => expect(result.current.status).toBe("success"));
    });
    vi.mocked(fetchSessionTranscript).mockClear();

    expect(sources[0]?.listeners.has("error")).toBe(false);

    act(() => sources[0]?.onerror?.(new Event("error")));
    await act(async () => vi.advanceTimersByTimeAsync(250));
    act(() => sources[1]?.onerror?.(new Event("error")));
    await act(async () => vi.advanceTimersByTimeAsync(500));

    expect(sources).toHaveLength(3);
    expect(fetchSessionTranscript).not.toHaveBeenCalled();
  });

  it("Should project terminal failure state and close without reconnecting", async () => {
    vi.useFakeTimers();
    vi.mocked(fetchSession).mockResolvedValue(sessionWithState("stopped"));
    const queryClient = createQueryClient();
    seedActiveSession(queryClient);
    const { result, sources } = renderLiveTail({ queryClient });
    await act(async () => {
      await vi.waitFor(() => expect(result.current.status).toBe("success"));
    });

    act(() => {
      sources[0]?.emit(
        "session_stopped",
        {
          agent_name: primarySessionFixture.agent_name,
          content: {},
          failure: { kind: "process_exit", summary: "provider exited before response" },
          id: "session-stopped-fixture",
          sequence: 9,
          session_id: SESSION_ID,
          spawn_depth: 0,
          stop_detail: "provider exited before response",
          stop_reason: "agent_crashed",
          timestamp: "2026-07-07T12:00:00Z",
          turn_id: "turn-terminal",
          type: "session_stopped",
        },
        "9"
      );
    });
    await act(async () => {
      await vi.waitFor(() =>
        expect(result.current.messages.at(-1)?.id).toBe(`session-stopped-${SESSION_ID}`)
      );
      await vi.advanceTimersByTimeAsync(4_000);
    });

    expect(sources[0]?.closed).toBe(true);
    expect(sources).toHaveLength(1);
    expect(JSON.stringify(result.current.messages.at(-1))).toContain(
      "provider exited before response"
    );
  });

  // Invariant: the notice of a failed stop is last only until the session continues.
  it("Should remove the failure notice when the session continues", async () => {
    vi.mocked(fetchSession).mockResolvedValue(sessionWithState("stopped"));
    const history = sessionTranscriptFixture.slice(0, 2);
    vi.mocked(fetchSessionTranscript).mockResolvedValue(transcriptResponse(history));
    const queryClient = createQueryClient();
    seedActiveSession(queryClient);
    const { result, sources, waitForSource } = renderLiveTail({ queryClient });
    await waitFor(() => expect(result.current.messages).toHaveLength(2));

    act(() =>
      emitStop(sources[0], {
        failure: { kind: "process_exit", summary: "provider exited before response" },
        stop_detail: "provider exited before response",
        stop_reason: "agent_crashed",
      })
    );
    await waitFor(() =>
      expect(result.current.messages.at(-1)?.id).toBe(`session-stopped-${SESSION_ID}`)
    );

    await waitFor(() => {
      expect(result.current.transport.phase).toBe("disabled");
      expect(queryClient.isFetching()).toBe(0);
    });

    // The next prompt makes the session active again, and the tail reopens.
    vi.mocked(fetchSession).mockResolvedValue(sessionWithState("active"));
    act(() => seedActiveSession(queryClient));
    await act(async () => waitForSource(2));
    act(() => {
      sources[1]?.emit(
        "transcript_delta",
        {
          cursor: 3,
          entries: [{ message: sessionTranscriptFixture[2]!, sequence: 3, start_sequence: 3 }],
          epoch: 1,
          generation: 1,
          has_more: false,
          max_sequence: 3,
          session_id: SESSION_ID,
        },
        "3"
      );
    });

    await waitFor(() =>
      expect(result.current.messages.map(message => message.id)).toEqual(
        sessionTranscriptFixture.slice(0, 3).map(message => message.id)
      )
    );
  });

  it("Should add no transcript notice for a stop that is not a failure", async () => {
    const stopped = { stop_detail: "inactivity", stop_reason: "timeout" } as const;
    vi.mocked(fetchSession).mockResolvedValue({ ...sessionWithState("stopped"), ...stopped });
    const history = sessionTranscriptFixture.slice(0, 2);
    vi.mocked(fetchSessionTranscript).mockResolvedValue(transcriptResponse(history));
    const queryClient = createQueryClient();
    seedActiveSession(queryClient);
    const { result, sources } = renderLiveTail({ queryClient });
    await waitFor(() => expect(result.current.messages).toHaveLength(2));

    act(() => emitStop(sources[0], stopped));

    await waitFor(() =>
      expect(
        queryClient.getQueryData<SessionPayload>(sessionKeys.detail(WORKSPACE_ID, SESSION_ID))
      ).toMatchObject({ state: "stopped", ...stopped })
    );
    const transcript = queryClient.getQueryData<SessionTranscriptData>(
      sessionKeys.transcript(WORKSPACE_ID, SESSION_ID)
    );
    expect(transcript?.pages[0]?.entries.map(entry => entry.message.id)).toEqual(
      history.map(message => message.id)
    );
  });

  it("Should apply accepted transcript frames before closing on a terminal frame", async () => {
    const queryClient = createQueryClient();
    seedActiveSession(queryClient);
    vi.mocked(fetchSessionTranscript).mockResolvedValue(
      transcriptResponse(sessionTranscriptFixture.slice(0, 2))
    );
    const { result, sources } = renderLiveTail({ queryClient });
    await act(async () => {
      await vi.waitFor(() => expect(result.current.status).toBe("success"));
    });

    act(() => {
      sources[0]?.emit(
        "transcript_delta",
        {
          cursor: 3,
          entries: [{ message: sessionTranscriptFixture[2]!, sequence: 3, start_sequence: 3 }],
          epoch: 1,
          generation: 1,
          has_more: false,
          max_sequence: 3,
          session_id: SESSION_ID,
        },
        "3"
      );
      sources[0]?.emit(
        "session_stopped",
        {
          agent_name: primarySessionFixture.agent_name,
          content: {},
          id: "session-stopped-after-delta",
          sequence: 4,
          session_id: SESSION_ID,
          spawn_depth: 0,
          timestamp: "2026-07-07T12:00:00Z",
          turn_id: "turn-terminal",
          type: "session_stopped",
        },
        "4"
      );
    });

    await waitFor(() => expect(result.current.messages).toHaveLength(3));
    expect(result.current.messages.at(-1)?.id).toBe(sessionTranscriptFixture[2]?.id);
    expect(sources[0]?.closed).toBe(true);
  });

  it("Should not open a stream for a stopped session", async () => {
    const queryClient = createQueryClient();
    queryClient.setQueryData(
      sessionKeys.detail(WORKSPACE_ID, SESSION_ID),
      sessionWithState("stopped")
    );
    vi.mocked(fetchSession).mockResolvedValue(sessionWithState("stopped"));

    const { result, sources } = renderLiveTail({ queryClient });
    await waitFor(() => expect(result.current.status).toBe("success"));
    expect(sources).toHaveLength(0);
  });

  it("Should suspend session-detail polling when live tail is disabled", async () => {
    vi.useFakeTimers();
    const queryClient = createQueryClient();
    seedActiveSession(queryClient);

    const { result, sources } = renderLiveTail({ enabled: false, queryClient });
    await act(async () => {
      await vi.waitFor(() => expect(result.current.status).toBe("success"));
    });
    await act(async () => vi.advanceTimersByTimeAsync(10_000));

    expect(fetchSession).not.toHaveBeenCalled();
    expect(sources).toHaveLength(0);
  });

  // Invariant: a drop never waits for a timer when a sign says that the connection is back.
  it("Should reopen a dropped stream at once when the window comes back", async () => {
    vi.useFakeTimers();
    const queryClient = createQueryClient();
    seedActiveSession(queryClient);
    const { sources, waitForSource } = renderLiveTail({ queryClient });
    await act(async () => waitForSource(1));

    act(() => sources[0]?.onerror?.(new Event("error")));
    expect(sources).toHaveLength(1);
    act(() => void window.dispatchEvent(new Event("pageshow")));
    expect(sources).toHaveLength(2);
    // The wake replaced the pending retry.
    await act(async () => vi.advanceTimersByTimeAsync(RECONNECT_MAX_DELAY_MS));
    expect(sources).toHaveLength(2);
  });

  // Invariant: a transport that gave up comes back without the operator, and its stated failure
  // stays until an update arrives, also when the first automatic attempt fails.
  it.each([
    ["the network returns", async () => void window.dispatchEvent(new Event("online"))],
    [
      "the slow retry elapses",
      async () => void (await vi.advanceTimersByTimeAsync(FAILED_RECONNECT_RETRY_MS)),
    ],
  ])("Should reopen a stream that gave up when %s", async (_case, comeBack) => {
    vi.useFakeTimers();
    const queryClient = createQueryClient();
    seedActiveSession(queryClient);
    const rendered = renderLiveTail({ queryClient });
    const { result, sources, waitForSource } = rendered;
    await exhaustReconnects(rendered);

    await act(async () => {
      await comeBack();
      await waitForSource(MAX_RECONNECT_ATTEMPTS + 2);
    });
    expect(result.current.transport).toMatchObject({
      failure: { attempts: MAX_RECONNECT_ATTEMPTS },
      phase: "failed",
    });
    act(() => sources.at(-1)?.onerror?.(new Event("error")));
    expect(result.current.transport.phase).toBe("failed");
    await act(async () => vi.advanceTimersByTimeAsync(RECONNECT_BASE_DELAY_MS));
    expect(sources).toHaveLength(MAX_RECONNECT_ATTEMPTS + 3);
    expect(isSessionTransportDisconnected(result.current.transport)).toBe(true);

    act(() =>
      sources.at(-1)?.emit("transcript_delta", clarifyDeltaFrame(textMessage("m-1", "one")), "2")
    );
    await act(async () => {
      await vi.waitFor(() => expect(result.current.transport.phase).toBe("live"));
    });
    expect(result.current.transport.failure).toBeNull();
    // The composer accepts a send again.
    expect(isSessionTransportDisconnected(result.current.transport)).toBe(false);
  });

  it("Should reopen a remote session's stream when its computer connects again", async () => {
    vi.useFakeTimers();
    const queryClient = createQueryClient();
    const computer = DEFAULT_COMPUTERS_LIST.computers[0]!;
    const setComputerStatus = (status: "connected" | "offline") =>
      queryClient.setQueryData(computersListOptions().queryKey, {
        ...DEFAULT_COMPUTERS_LIST,
        computers: [{ ...computer, status }],
      });
    setComputerStatus("offline");
    const rendered = renderLiveTail({ computerId: computer.id, queryClient });
    await exhaustReconnects(rendered);

    await act(async () => {
      setComputerStatus("connected");
      await vi.advanceTimersByTimeAsync(1);
    });
    await act(async () => rendered.waitForSource(MAX_RECONNECT_ATTEMPTS + 2));
    expect(rendered.sources).toHaveLength(MAX_RECONNECT_ATTEMPTS + 2);
  });

  // Invariant: retries are bounded (US-018.AC-2). Past the cap the transport reads
  // `failed` with the count and waits, and the operator's Try again at once rereads
  // the transcript and reopens the stream from the durable cursor with a fresh budget.
  it("Should give up visibly after the reconnect cap and reopen at once on Try again", async () => {
    vi.useFakeTimers();
    const queryClient = createQueryClient();
    seedActiveSession(queryClient);
    queryClient.setQueryData(
      sessionKeys.transcript(WORKSPACE_ID, SESSION_ID),
      seededTranscriptData(transcriptPage([sessionTranscriptFixture[0]!], { firstSequence: 1 }))
    );
    const { result, sources, waitForSource } = renderLiveTail({ queryClient });
    await act(async () => {
      await waitForSource(1);
      expect(sources).toHaveLength(1);
    });
    vi.mocked(fetchSessionTranscript).mockClear();

    for (let attempt = 1; attempt <= MAX_RECONNECT_ATTEMPTS; attempt += 1) {
      act(() => sources.at(-1)?.onerror?.(new Event("error")));
      expect(result.current.transport).toMatchObject({
        phase: "waiting-reconnect",
        reconnectAttempt: attempt,
      });
      await act(async () => vi.advanceTimersByTimeAsync(4_000));
    }
    expect(sources).toHaveLength(MAX_RECONNECT_ATTEMPTS + 1);
    expect(result.current.transport.phase).toBe("connecting");

    // One more failure crosses the cap: no new source for now, a stated failure.
    act(() => sources.at(-1)?.onerror?.(new Event("error")));
    await act(async () => vi.advanceTimersByTimeAsync(10_000));
    expect(sources).toHaveLength(MAX_RECONNECT_ATTEMPTS + 1);
    expect(sources.at(-1)?.closed).toBe(true);
    expect(result.current.transport.phase).toBe("failed");
    expect(result.current.transport.failure?.attempts).toBe(MAX_RECONNECT_ATTEMPTS);
    expect(fetchSessionTranscript).not.toHaveBeenCalled();

    const retryRead = createDeferred<void>();
    vi.mocked(fetchSessionTranscript).mockImplementationOnce(async () => {
      retryRead.resolve();
      return transcriptResponse([]);
    });
    act(() => result.current.retry());
    await act(async () => {
      await retryRead.promise;
      expect(fetchSessionTranscript).toHaveBeenCalledTimes(1);
      await waitForSource(MAX_RECONNECT_ATTEMPTS + 2);
      expect(sources).toHaveLength(MAX_RECONNECT_ATTEMPTS + 2);
    });
    expect(sources.at(-1)?.url).toBe(`${STREAM_URL}&after_sequence=1&epoch=1&generation=1`);
    expect(result.current.transport.phase).toBe("connecting");
    expect(result.current.transport.failure).toBeNull();
  });

  // Invariant: the session's stream-backed reads see its stream as live exactly while this
  // tail holds the live edge, so a dropped or closed stream returns them to fallback polling.
  it("Should mark the session stream live only while the transport is on the live edge", async () => {
    vi.useFakeTimers();
    const queryClient = createQueryClient();
    seedActiveSession(queryClient);
    const { result, sources, waitForSource, unmount } = renderLiveTail({ queryClient });
    await act(async () => {
      await waitForSource(1);
      expect(sources).toHaveLength(1);
    });
    expect(isSessionStreamLive(SESSION_ID)).toBe(false);

    act(() =>
      sources[0]?.emit("transcript_delta", clarifyDeltaFrame(textMessage("m-1", "one")), "2")
    );
    await act(async () => {
      await vi.waitFor(() => expect(result.current.transport.phase).toBe("live"));
    });
    expect(isSessionStreamLive(SESSION_ID)).toBe(true);

    act(() => sources[0]?.onerror?.(new Event("error")));
    expect(result.current.transport.phase).toBe("waiting-reconnect");
    expect(isSessionStreamLive(SESSION_ID)).toBe(false);

    await act(async () => vi.advanceTimersByTimeAsync(250));
    act(() =>
      sources[1]?.emit("transcript_delta", clarifyDeltaFrame(textMessage("m-2", "two")), "3")
    );
    await act(async () => {
      await vi.waitFor(() => expect(result.current.transport.phase).toBe("live"));
    });
    expect(isSessionStreamLive(SESSION_ID)).toBe(true);
    unmount();
    expect(isSessionStreamLive(SESSION_ID)).toBe(false);
  });

  // Invariant: a mounted stream-backed read switches cadence when stream ownership changes,
  // not after the timer it armed under the previous ownership.
  it("Should re-arm stream-backed reads at once when the stream gains or loses the live edge", async () => {
    vi.useFakeTimers();
    vi.mocked(fetchSessionUsage).mockResolvedValue({} as never);
    const queryClient = createQueryClient();
    seedActiveSession(queryClient);
    // The read lives in its own root, as in production, so live-tail renders never touch it.
    renderHook(() => useQuery(sessionUsageOptions(WORKSPACE_ID, SESSION_ID, "active")), {
      wrapper: createWrapper(queryClient),
    });
    await act(async () => vi.advanceTimersByTimeAsync(1));
    expect(fetchSessionUsage).toHaveBeenCalledTimes(1);

    const { result, sources, waitForSource } = renderLiveTail({ queryClient });
    await act(async () => {
      await waitForSource(1);
      expect(sources).toHaveLength(1);
    });
    act(() =>
      sources[0]?.emit("transcript_delta", clarifyDeltaFrame(textMessage("m-1", "one")), "2")
    );
    await act(async () => {
      await vi.waitFor(() => expect(result.current.transport.phase).toBe("live"));
    });
    await act(async () => vi.advanceTimersByTimeAsync(6_000));
    expect(fetchSessionUsage).toHaveBeenCalledTimes(1);

    act(() => sources[0]?.onerror?.(new Event("error")));
    await act(async () => vi.advanceTimersByTimeAsync(5_100));
    expect(fetchSessionUsage).toHaveBeenCalledTimes(2);
  });

  // Invariant: a reopen after a drop reads "catching up" until the replayed frames drain,
  // then the live edge; the transport records when it was last live and when it degraded.
  it("Should read catching up after a drop until the replay drains", async () => {
    vi.useFakeTimers();
    vi.setSystemTime(100_000);
    const queryClient = createQueryClient();
    seedActiveSession(queryClient);
    const { result, sources, waitForSource } = renderLiveTail({ queryClient });
    await act(async () => {
      await waitForSource(1);
      expect(sources).toHaveLength(1);
    });
    expect(result.current.transport.phase).toBe("connecting");
    expect(result.current.transport.degradedAt).toBeGreaterThanOrEqual(100_000);

    act(() =>
      sources[0]?.emit("transcript_delta", clarifyDeltaFrame(textMessage("m-1", "one")), "2")
    );
    await act(async () => {
      await vi.waitFor(() => expect(result.current.transport.phase).toBe("live"));
    });
    expect(result.current.transport.catchingUp).toBe(false);
    expect(result.current.transport.degradedAt).toBeNull();
    expect(result.current.transport.lastLiveAt).toBeGreaterThanOrEqual(100_000);

    // A frame on a live stream wakes no transport reader; the drop still names its instant.
    const liveTransport = result.current.transport;
    vi.setSystemTime(103_000);
    act(() =>
      sources[0]?.emit("transcript_delta", clarifyDeltaFrame(textMessage("m-1", "one more")), "2")
    );
    expect(result.current.transport).toBe(liveTransport);

    vi.setSystemTime(105_000);
    act(() => sources[0]?.onerror?.(new Event("error")));
    expect(result.current.transport).toMatchObject({
      degradedAt: 105_000,
      lastLiveAt: 103_000,
      phase: "waiting-reconnect",
      reconnectAttempt: 1,
    });
    await act(async () => vi.advanceTimersByTimeAsync(250));
    expect(sources).toHaveLength(2);
    expect(result.current.transport).toMatchObject({ catchingUp: true, phase: "connecting" });

    act(() =>
      sources[1]?.emit(
        "transcript_delta",
        {
          ...clarifyDeltaFrame(textMessage("m-2", "two")),
          cursor: 3,
          max_sequence: 3,
          entries: [{ message: textMessage("m-2", "two"), sequence: 3, start_sequence: 3 }],
        },
        "3"
      )
    );
    await act(async () => {
      await vi.waitFor(() =>
        expect(result.current.messages.map(message => message.id)).toContain("m-2")
      );
    });
    expect(result.current.transport).toMatchObject({
      catchingUp: false,
      phase: "live",
      reconnectAttempt: 0,
    });
  });

  // Invariant: a reset snapshot over loaded history of another generation is stated
  // (US-017.AC-3): the view follows the daemon and names the generation it moved to.
  it("Should state a history reset when a reset snapshot replaces another generation", async () => {
    const queryClient = createQueryClient();
    seedActiveSession(queryClient);
    queryClient.setQueryData(
      sessionKeys.transcript(WORKSPACE_ID, SESSION_ID),
      seededTranscriptData(transcriptPage([sessionTranscriptFixture[0]!], { firstSequence: 1 }))
    );
    const { result, sources, waitForSource } = renderLiveTail({ queryClient });
    await waitForSource(1);
    expect(sources).toHaveLength(1);
    expect(result.current.transport.historyReset).toBeNull();

    act(() => {
      sources[0]?.emit(
        "transcript_snapshot",
        {
          entries: [{ message: sessionTranscriptFixture[2]!, sequence: 3, start_sequence: 3 }],
          epoch: 1,
          generation: 4,
          has_older: false,
          max_sequence: 3,
          reason: "generation_mismatch",
          reset: true,
          session_id: SESSION_ID,
        },
        "3"
      );
    });
    await waitFor(() =>
      expect(result.current.messages.map(message => message.id)).toEqual([
        sessionTranscriptFixture[2]?.id,
      ])
    );
    expect(result.current.transport.historyReset?.generation).toBe(4);
  });

  // Invariant (task_06 req. 2 client half): `stream.consumer_degraded` marks the view as
  // catching up until an applied frame reaches `through_sequence` — an empty delta carrying
  // the watermark counts; an unrelated empty apply queue does not end it. The event carries
  // no SSE id and never moves the resume cursor.
  it("Should read catching up from a shed marker until the replay reaches its watermark", async () => {
    vi.useFakeTimers();
    const queryClient = createQueryClient();
    seedActiveSession(queryClient);
    const { result, sources, waitForSource } = renderLiveTail({ queryClient });
    await act(async () => {
      await waitForSource(1);
      expect(sources).toHaveLength(1);
    });
    act(() =>
      sources[0]?.emit("transcript_delta", clarifyDeltaFrame(textMessage("m-1", "one")), "2")
    );
    await act(async () => {
      await vi.waitFor(() => expect(result.current.transport.phase).toBe("live"));
    });
    expect(result.current.transport.catchingUp).toBe(false);

    act(() =>
      sources[0]?.emit("stream.consumer_degraded", {
        after_sequence: 2,
        refresh: true,
        session_id: SESSION_ID,
        through_sequence: 6,
      })
    );
    expect(result.current.transport.catchingUp).toBe(true);
    expect(result.current.transport.phase).toBe("live");
    expect(isSessionStreamLive(SESSION_ID)).toBe(false);

    // A frame short of the watermark drains the queue but does not end the catch-up.
    const frame = (id: string, sequence: number) => ({
      ...clarifyDeltaFrame(textMessage(id, id)),
      cursor: sequence,
      entries: [{ message: textMessage(id, id), sequence, start_sequence: sequence }],
      max_sequence: sequence,
    });
    act(() => sources[0]?.emit("transcript_delta", frame("m-4", 4), "4"));
    await act(async () => {
      await vi.waitFor(() =>
        expect(result.current.messages.map(message => message.id)).toContain("m-4")
      );
    });
    expect(result.current.transport.catchingUp).toBe(true);
    expect(isSessionStreamLive(SESSION_ID)).toBe(false);

    // An empty delta carrying the watermark cursor ends it.
    act(() =>
      sources[0]?.emit(
        "transcript_delta",
        { ...frame("m-4", 4), cursor: 6, entries: [], max_sequence: 6 },
        "6"
      )
    );
    await act(async () => {
      await vi.waitFor(() => expect(result.current.transport.catchingUp).toBe(false));
    });
    expect(isSessionStreamLive(SESSION_ID)).toBe(true);
    // The marker never advanced the resume cursor on its own: the reconnect resumes after 6, the last applied frame.
    act(() => sources[0]?.onerror?.(new Event("error")));
    await act(async () => vi.advanceTimersByTimeAsync(250));
    expect(sources[1]?.url).toBe(`${STREAM_URL}&after_sequence=6&epoch=1&generation=1`);
  });

  // Invariant (US-017.EC-1): a reset in the SAME generation — retention erased the
  // cursor the view held — is stated with the daemon's reason, not only a generation change.
  it("Should state a same-generation reset with the daemon's reason", async () => {
    const queryClient = createQueryClient();
    seedActiveSession(queryClient);
    queryClient.setQueryData(
      sessionKeys.transcript(WORKSPACE_ID, SESSION_ID),
      seededTranscriptData(transcriptPage([sessionTranscriptFixture[0]!], { firstSequence: 1 }))
    );
    const { result, sources, waitForSource } = renderLiveTail({ queryClient });
    await waitForSource(1);
    expect(sources).toHaveLength(1);

    act(() => {
      sources[0]?.emit(
        "transcript_snapshot",
        {
          entries: [{ message: sessionTranscriptFixture[2]!, sequence: 40, start_sequence: 40 }],
          epoch: 1,
          generation: 1,
          has_older: false,
          max_sequence: 40,
          reason: "cursor_expired",
          reset: true,
          session_id: SESSION_ID,
        },
        "40"
      );
    });
    await waitFor(() =>
      expect(result.current.messages.map(message => message.id)).toEqual([
        sessionTranscriptFixture[2]?.id,
      ])
    );
    expect(result.current.transport.historyReset).toMatchObject({
      generation: 1,
      reason: "cursor_expired",
    });
  });
});

// Invariant: named usage signals trigger two bounded rereads and never advance transcript cursors.
// Owner and canonical suite: live-tail orchestration (the fake source owns the stream I/O boundary).
describe("Session context stream signals", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(fetchSession).mockResolvedValue(sessionWithState("active"));
    vi.mocked(fetchSessionTranscript).mockResolvedValue(transcriptResponse([]));
  });
  afterEach(() => {
    vi.useRealTimers();
    vi.restoreAllMocks();
  });

  it("Should reread usage once for changes included in the first snapshot", async () => {
    const queryClient = createQueryClient();
    seedActiveSession(queryClient);
    const queryKey = sessionKeys.usage(WORKSPACE_ID, SESSION_ID);
    queryClient.setQueryData(queryKey, { turn_count: 1 });
    const queryFn = vi.fn(async () => ({ turn_count: 2 }));
    const observer = new QueryObserver(queryClient, { queryKey, queryFn, staleTime: Infinity });
    const unsubscribe = observer.subscribe(() => undefined);
    const { sources, waitForSource, unmount } = renderLiveTail({ queryClient });
    await waitForSource(1);
    expect(queryFn).not.toHaveBeenCalled();
    act(() =>
      sources[0]!.emit("transcript_snapshot", {
        entries: [],
        epoch: 1,
        generation: 1,
        has_older: false,
        max_sequence: 412,
        reset: false,
        session_id: SESSION_ID,
      })
    );
    await waitFor(() => expect(queryClient.getQueryData(queryKey)).toEqual({ turn_count: 2 }));
    expect(queryFn).toHaveBeenCalledTimes(1);
    expect(
      queryClient.getQueryData(sessionKeys.contextReset(WORKSPACE_ID, SESSION_ID))
    ).toBeUndefined();
    unmount();
    unsubscribe();
    queryClient.clear();
  });

  it("Should register and detach the named usage listener and debounce burst rereads", async () => {
    vi.useFakeTimers();
    const queryClient = createQueryClient();
    seedActiveSession(queryClient);
    const usageReads = [
      sessionKeys.usage(WORKSPACE_ID, SESSION_ID),
      sessionKeys.usageTurns(WORKSPACE_ID, SESSION_ID),
    ].map(queryKey => {
      queryClient.setQueryData(queryKey, {});
      const queryFn = vi.fn(async () => ({}));
      const observer = new QueryObserver(queryClient, { queryKey, queryFn, staleTime: Infinity });
      return { queryFn, unsubscribe: observer.subscribe(() => undefined) };
    });
    const { sources, waitForSource, unmount } = renderLiveTail({ queryClient });
    await act(async () => {
      await waitForSource(1);
      expect(sources).toHaveLength(1);
    });
    const source = sources[0]!;
    expect(source.listeners.get("session_usage_changed")?.size).toBe(1);
    const before = queryClient.getQueryData(sessionKeys.transcript(WORKSPACE_ID, SESSION_ID));
    act(() => {
      for (const sequence of [412, 413, 414])
        source.emit("session_usage_changed", { sequence, turn_id: "turn-12", kind: "usage" });
    });
    await act(async () => vi.advanceTimersByTimeAsync(249));
    for (const read of usageReads) expect(read.queryFn).not.toHaveBeenCalled();
    await act(async () => vi.advanceTimersByTimeAsync(1));
    for (const read of usageReads) expect(read.queryFn).toHaveBeenCalledTimes(1);
    expect(queryClient.getQueryData(sessionKeys.transcript(WORKSPACE_ID, SESSION_ID))).toBe(before);
    act(() =>
      source.emit("session_usage_changed", { sequence: 415, turn_id: "turn-12", kind: "done" })
    );
    unmount();
    for (const read of usageReads) expect(read.queryFn).toHaveBeenCalledTimes(2);
    await act(async () => vi.advanceTimersByTimeAsync(250));
    for (const read of usageReads) {
      expect(read.queryFn).toHaveBeenCalledTimes(2);
      read.unsubscribe();
    }
    expect(source.listeners.get("session_usage_changed")?.size).toBe(0);
    expect(source.closed).toBe(true);
    queryClient.clear();
  });

  it("Should finish a usage read in progress and reread once for the changes during it", async () => {
    vi.useFakeTimers();
    const queryClient = createQueryClient();
    seedActiveSession(queryClient);
    const queryKey = sessionKeys.usage(WORKSPACE_ID, SESSION_ID);
    queryClient.setQueryData(queryKey, { turn_count: 1 });
    const reads: { signal: AbortSignal; answer: (value: { turn_count: number }) => void }[] = [];
    const observer = new QueryObserver(queryClient, {
      queryKey,
      queryFn: ({ signal }) =>
        new Promise<{ turn_count: number }>(answer => reads.push({ signal, answer })),
      staleTime: Infinity,
    });
    const unsubscribe = observer.subscribe(() => undefined);
    const { sources, waitForSource, unmount } = renderLiveTail({ queryClient });
    await act(async () => {
      await waitForSource(1);
    });
    const change = async (sequence: number) => {
      act(() =>
        sources[0]!.emit("session_usage_changed", { sequence, turn_id: "turn-12", kind: "usage" })
      );
      await act(async () => vi.advanceTimersByTimeAsync(250));
    };

    for (const sequence of [412, 413, 414]) await change(sequence);
    expect(reads).toHaveLength(1);
    expect(reads[0]!.signal.aborted).toBe(false);

    await act(async () => {
      reads[0]!.answer({ turn_count: 2 });
      await vi.advanceTimersByTimeAsync(0);
    });
    expect(queryClient.getQueryData(queryKey)).toEqual({ turn_count: 2 });
    expect(reads).toHaveLength(2);

    await act(async () => {
      reads[1]!.answer({ turn_count: 3 });
      await vi.advanceTimersByTimeAsync(0);
    });
    expect(queryClient.getQueryData(queryKey)).toEqual({ turn_count: 3 });
    expect(reads).toHaveLength(2);
    unmount();
    unsubscribe();
    queryClient.clear();
  });

  it("Should not reread usage from a transcript delta and should clear retention on explicit reset", async () => {
    const queryClient = createQueryClient();
    seedActiveSession(queryClient);
    const { sources, waitForSource, unmount } = renderLiveTail({ queryClient });
    await waitForSource(1);
    expect(sources).toHaveLength(1);
    const usageKeys = [
      sessionKeys.usage(WORKSPACE_ID, SESSION_ID),
      sessionKeys.usageTurns(WORKSPACE_ID, SESSION_ID),
    ];
    for (const key of usageKeys) queryClient.setQueryData(key, {});
    act(() =>
      sources[0]!.emit("transcript_delta", {
        cursor: 5,
        entries: [],
        epoch: 1,
        generation: 1,
        has_more: false,
        max_sequence: 5,
        session_id: SESSION_ID,
      })
    );
    await waitFor(() =>
      expect(
        queryClient.getQueryData<SessionTranscriptData>(
          sessionKeys.transcript(WORKSPACE_ID, SESSION_ID)
        )?.pages[0]?.cursor
      ).toBe(5)
    );
    for (const key of usageKeys) expect(queryClient.getQueryState(key)?.isInvalidated).toBe(false);
    queryClient.setQueryData(sessionKeys.usage(WORKSPACE_ID, SESSION_ID), {
      context: { state: "reported", sequence: 412, used: 89_700 },
      turn_count: 12,
    });
    act(() =>
      sources[0]!.emit("transcript_snapshot", {
        entries: [],
        epoch: 2,
        generation: 2,
        has_older: false,
        max_sequence: 0,
        cursor: 0,
        session_id: SESSION_ID,
        reset: "conversation_cleared",
      })
    );
    await waitFor(() =>
      expect(queryClient.getQueryData(sessionKeys.contextReset(WORKSPACE_ID, SESSION_ID))).toBe(1)
    );
    expect(queryClient.getQueryData(sessionKeys.usage(WORKSPACE_ID, SESSION_ID))).toBeUndefined();
    unmount();
    queryClient.clear();
  });
});
