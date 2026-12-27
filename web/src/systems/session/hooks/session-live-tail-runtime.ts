import {
  appendSyntheticTranscriptMessage,
  applyTranscriptDelta,
  applyTranscriptSnapshot,
  parseStreamPayload,
  reconcileTranscriptTail,
  transcriptFrameCanApply,
  transcriptPageFromResponse,
  transcriptStreamCursor,
  withoutSupersededEntries,
  numberFromEventID,
} from "@compozy/client-core";
import type { QueryClient } from "@tanstack/react-query";

import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import { buildSessionStreamUrl, fetchSessionTranscript } from "../adapters/session-api";
import { normalizeTranscriptEntries } from "../lib/message-schemas";
import { sessionKeys } from "../lib/query-keys";
import {
  createSessionLiveQueryInvalidator,
  invalidateSessionUsageQueries,
} from "../lib/session-query-invalidation";
import {
  formatSessionDebugError,
  recordSessionDebugEvent,
  SESSION_DEBUG_EVENTS,
} from "../lib/session-observability";
import {
  hasLoadedTranscriptHistory,
  type SessionTranscriptData,
} from "../lib/session-transcript-query";
import {
  applySubagentsSnapshot,
  applySubagentRemoved,
  applySubagentUpdated,
  EMPTY_SUBAGENT_ROSTER,
  markSubagentRosterStale,
  type SubagentRoster,
} from "../lib/subagent-roster";
import type {
  NormalizedSessionTranscriptEntry,
  SessionConsumerDegradedPayload,
  SessionEventPayload,
  SessionPayload,
  SubagentsSnapshotPayload,
  SubagentRemovedPayload,
  SubagentUpdatedPayload,
  TranscriptDeltaPayload,
  TranscriptSnapshotPayload,
} from "../types";
import { applySessionMoveEventsToCache } from "../lib/session-move-events";
import {
  entriesContainSurface,
  createWakeSignalReader,
  expandTranscriptPatches,
  terminalFailureMessage,
} from "./session-live-tail-helpers";
import type {
  SessionLiveTailAppliedFrame,
  SessionLiveTailBatchResult,
  SessionLiveTailBatchStop,
  SessionLiveTailFrame,
  SessionLiveTailRuntime,
  SessionLiveTailStreamHandlers,
} from "./session-live-tail-store-contract";
import {
  attachSessionStreamSource,
  type SessionStreamEventSourceFactory,
} from "./session-stream-source";

interface CreateSessionLiveTailRuntimeOptions {
  computerId?: ComputerId;
  eventSourceFactory: SessionStreamEventSourceFactory;
  queryClient: QueryClient;
  sessionId: string;
  workspaceId: string;
  /**
   * The shortest gap between catalog rereads caused by transcript delta bursts (`0`: every
   * burst). A session shown over its own board (#1052) spaces them out: rereading every column
   * per streamed burst would re-render the board under the drawer, yet a periodic reread still
   * repairs a catalog event the board missed, well before its own 60 s reread.
   */
  catalogDeltaRefreshMs?: number;
}

/** The catalog-stream wake's own throttle: the drawer's board rereads no more often than it. */
export const SESSION_BOARD_DRAWER_CATALOG_REFRESH_MS = 5_000;

const normalizeEntries = (
  entries: TranscriptSnapshotPayload["entries"] | TranscriptDeltaPayload["entries"]
): Promise<NormalizedSessionTranscriptEntry[]> => normalizeTranscriptEntries(entries);

interface NormalizedFrames {
  /** Normalized entries for the in-order prefix of frames that normalized. */
  entries: NormalizedSessionTranscriptEntry[][];
  failure: { error: unknown; index: number } | null;
}

/**
 * Normalizes every queued frame in one pass, and only the newest copy of an entry
 * that several frames carry. A rejected batch is retried frame by frame with all
 * its copies, so the frames before the failing one still apply, as they would have
 * one at a time.
 */
async function normalizeFrames(frames: readonly SessionLiveTailFrame[]): Promise<NormalizedFrames> {
  try {
    // Normalization may leave out an entry whose every part was invalid, so each
    // entry carries its frame instead of relying on per-frame offsets.
    // A later patch can depend on every earlier revision in this batch.
    const batches = frames.some(frame => frame.payload.entries.some(entry => entry.parts_patch))
      ? frames.map(frame => frame.payload.entries)
      : withoutSupersededEntries(frames.map(frame => frame.payload));
    const flat = await normalizeTranscriptEntries(
      batches.flatMap((kept, frameIndex) =>
        kept.map(entry => ({ entry, frameIndex, message: entry.message }))
      )
    );
    const entries: NormalizedSessionTranscriptEntry[][] = frames.map(() => []);
    for (const item of flat) {
      entries[item.frameIndex]!.push({ ...item.entry, message: item.message });
    }
    return { entries, failure: null };
  } catch {
    const entries: NormalizedSessionTranscriptEntry[][] = [];
    for (const frame of frames) {
      try {
        entries.push(await normalizeEntries(frame.payload.entries));
      } catch (error) {
        return { entries, failure: { error, index: entries.length } };
      }
    }
    return { entries, failure: null };
  }
}

function reportInvalidationFailure(surface: string, error: unknown): void {
  console.error(`Failed to invalidate ${surface}`, error);
}

export function createSessionLiveTailRuntime({
  computerId,
  eventSourceFactory,
  queryClient,
  sessionId,
  workspaceId,
  catalogDeltaRefreshMs = SESSION_BOARD_DRAWER_CATALOG_REFRESH_MS,
}: CreateSessionLiveTailRuntimeOptions): SessionLiveTailRuntime {
  const invalidateLive = createSessionLiveQueryInvalidator(
    queryClient,
    workspaceId,
    sessionId,
    computerId,
    catalogDeltaRefreshMs
  );
  const keys = sessionKeys.forComputer(computerId);
  const transcriptQueryKey = keys.transcript(workspaceId, sessionId);
  const readTranscript = () => queryClient.getQueryData<SessionTranscriptData>(transcriptQueryKey);
  const readCursor = () => transcriptStreamCursor(readTranscript()).afterSequence ?? 0;
  const subagentRosterKey = keys.subagentRoster(workspaceId, sessionId);
  const updateSubagentRoster = (update: (roster: SubagentRoster) => SubagentRoster) => {
    queryClient.setQueryData<SubagentRoster>(subagentRosterKey, existing =>
      update(existing ?? EMPTY_SUBAGENT_ROSTER)
    );
  };

  // One reader for the tail, not for one stream: a reconnect sends the running turn again.
  const readWakeSignals = createWakeSignalReader();

  const invalidateSessionSurfaces = (reason?: "delta") => {
    void invalidateLive(reason).catch(error =>
      reportInvalidationFailure("session live queries", error)
    );
  };

  const invalidateExact = (queryKey: readonly unknown[], surface: string) => {
    void queryClient
      .invalidateQueries({ queryKey, exact: true })
      .catch(error => reportInvalidationFailure(surface, error));
  };

  const refreshTranscript = async (signal: AbortSignal): Promise<void> => {
    const response = isRemoteComputerId(computerId)
      ? await fetchSessionTranscript(workspaceId, sessionId, {}, signal, computerId)
      : await fetchSessionTranscript(workspaceId, sessionId, {}, signal);
    if (signal.aborted) return;
    const tail = transcriptPageFromResponse(response);
    queryClient.setQueryData<SessionTranscriptData>(transcriptQueryKey, existing =>
      reconcileTranscriptTail(existing, tail)
    );
  };

  const refreshUsage = () => {
    void invalidateSessionUsageQueries(queryClient, workspaceId, sessionId, computerId).catch(
      error => reportInvalidationFailure("session usage", error)
    );
  };

  const syncSnapshotUsage = (applied: readonly SessionLiveTailAppliedFrame[]) => {
    const resets = applied.filter(
      ({ frame }) => frame.kind === "snapshot" && frame.payload.reset
    ).length;
    if (resets > 0) {
      void queryClient.resetQueries({
        queryKey: keys.usage(workspaceId, sessionId),
        exact: true,
      });
      void queryClient.resetQueries({
        queryKey: keys.usageTurns(workspaceId, sessionId),
        exact: true,
      });
      queryClient.setQueryData<number>(
        keys.contextReset(workspaceId, sessionId),
        value => (value ?? 0) + resets
      );
    } else if (
      applied.some(({ frame }) => frame.kind === "snapshot" && frame.payload.max_sequence > 0)
    ) {
      // The usage read can finish just before the snapshot. The stream only
      // reports changes after its watermark, even when the session has stopped.
      refreshUsage();
    }
  };

  const applyFrames = async (
    frames: readonly SessionLiveTailFrame[],
    signal: AbortSignal
  ): Promise<SessionLiveTailBatchResult> => {
    const [head] = frames;
    if (!head || !transcriptFrameCanApply(readTranscript(), head.payload)) {
      return { applied: [], stop: "mismatch" };
    }

    const normalized = await normalizeFrames(frames);
    if (signal.aborted) return { applied: [], stop: "cancelled" };
    const applied: SessionLiveTailAppliedFrame[] = [];
    let stop: SessionLiveTailBatchStop | null = null;
    // One cache write for the whole batch; each frame still checks the fences
    // its predecessor left, so ordering and gap detection match per-frame writes.
    queryClient.setQueryData<SessionTranscriptData>(transcriptQueryKey, existing => {
      applied.length = 0;
      stop = null;
      let data = existing;
      for (const [index, normalizedEntries] of normalized.entries.entries()) {
        const frame = frames[index]!;
        const patch = frame.payload.entries.some(entry => entry.parts_patch);
        const entries = patch
          ? expandTranscriptPatches(data, normalizedEntries)
          : normalizedEntries;
        if (
          !transcriptFrameCanApply(data, frame.payload) ||
          !entries ||
          (patch &&
            (frame.kind !== "delta" || normalizedEntries.length !== frame.payload.entries.length))
        ) {
          stop = "mismatch";
          break;
        }
        // A reset snapshot over loaded history of another generation is a stated
        // history rewrite (rewind, clear, retention), not a silent replacement.
        const result =
          frame.kind === "snapshot" && frame.payload.reset && hasLoadedTranscriptHistory(data)
            ? "reset"
            : "applied";
        data =
          frame.kind === "snapshot"
            ? applyTranscriptSnapshot(data, { ...frame.payload, entries }, frame.cursor)
            : applyTranscriptDelta(data, { ...frame.payload, entries }, frame.cursor);
        applied.push({ frame, result });
      }
      return data;
    });
    if (stop === null && normalized.failure) {
      stop = { error: normalized.failure.error, frame: frames[normalized.failure.index]! };
    }

    syncSnapshotUsage(applied);
    return { applied, stop };
  };

  const applyTerminal = (payload: SessionEventPayload | null, sequence: number) => {
    if (!payload) return;
    const patchTerminal = (existing: SessionPayload | undefined) =>
      existing
        ? {
            ...existing,
            failure: payload.failure ?? existing.failure,
            state: "stopped" as const,
            stop_detail: payload.stop_detail ?? existing.stop_detail,
            stop_reason: payload.stop_reason ?? existing.stop_reason,
            updated_at: payload.timestamp || existing.updated_at,
          }
        : existing;
    queryClient.setQueryData<SessionPayload>(keys.detail(workspaceId, sessionId), patchTerminal);
    const byIdRoot = keys.byIdRoot(sessionId);
    queryClient.setQueriesData<SessionPayload>(
      { queryKey: byIdRoot, predicate: query => query.queryKey.length === byIdRoot.length + 1 },
      patchTerminal
    );
    const failureMessage = terminalFailureMessage(payload, sessionId);
    if (failureMessage) {
      queryClient.setQueryData<SessionTranscriptData>(transcriptQueryKey, existing =>
        appendSyntheticTranscriptMessage(existing, failureMessage, sequence)
      );
    }
  };

  const openStream = (handlers: SessionLiveTailStreamHandlers) => {
    updateSubagentRoster(markSubagentRosterStale);
    const streamCursor = transcriptStreamCursor(readTranscript());
    const source = eventSourceFactory(
      buildSessionStreamUrl(workspaceId, sessionId, streamCursor, computerId)
    );
    recordSessionDebugEvent(SESSION_DEBUG_EVENTS.sseOpen, {
      cursor: streamCursor.afterSequence ?? 0,
      session_id: sessionId,
      workspace_id: workspaceId,
    });

    const snapshotListener: EventListener = event => {
      const message = event as MessageEvent;
      const payload = parseStreamPayload<TranscriptSnapshotPayload>(message.data);
      if (!payload) return;
      if (entriesContainSurface(payload.entries))
        invalidateExact(keys.surfaces(workspaceId, sessionId), "session surfaces");
      handlers.frame({
        ...readWakeSignals(payload.entries),
        cursor: Math.max(payload.max_sequence, numberFromEventID(message.lastEventId) ?? 0),
        kind: "snapshot",
        payload,
      });
    };
    const deltaListener: EventListener = event => {
      const message = event as MessageEvent;
      const payload = parseStreamPayload<TranscriptDeltaPayload>(message.data);
      if (!payload) return;
      if (entriesContainSurface(payload.entries))
        invalidateExact(keys.surfaces(workspaceId, sessionId), "session surfaces");
      handlers.frame({
        ...readWakeSignals(payload.entries),
        cursor: Math.max(payload.cursor, numberFromEventID(message.lastEventId) ?? 0),
        kind: "delta",
        payload,
      });
    };
    const terminalListener: EventListener = event => {
      const message = event as MessageEvent;
      const payload = parseStreamPayload<SessionEventPayload>(message.data);
      const sequence = Math.max(
        payload?.sequence ?? 0,
        numberFromEventID(message.lastEventId) ?? 0
      );
      handlers.terminal(payload, sequence);
    };
    const goalSnapshotListener: EventListener = () => handlers.goalChanged();
    const commandsChangedListener: EventListener = () => handlers.commandsChanged();
    const degradedListener: EventListener = event => {
      const payload = parseStreamPayload<SessionConsumerDegradedPayload>(
        (event as MessageEvent).data
      );
      // No SSE id on this event: it never advances the resume cursor.
      if (!payload || typeof payload.through_sequence !== "number") return;
      handlers.degraded(payload.through_sequence);
    };

    const subagentsSnapshotListener: EventListener = event => {
      const payload = parseStreamPayload<SubagentsSnapshotPayload>((event as MessageEvent).data);
      if (!payload) return;
      updateSubagentRoster(() => applySubagentsSnapshot(payload));
    };
    const subagentUpdatedListener: EventListener = event => {
      const payload = parseStreamPayload<SubagentUpdatedPayload>((event as MessageEvent).data);
      if (!payload?.subagent) return;
      updateSubagentRoster(roster => applySubagentUpdated(roster, payload));
    };
    const subagentRemovedListener: EventListener = event => {
      const payload = parseStreamPayload<SubagentRemovedPayload>((event as MessageEvent).data);
      // The stream belongs to one parent; a frame naming another session is not ours.
      if (!payload?.subagent_id || payload.session_id !== sessionId) return;
      const { subagent_id } = payload;
      updateSubagentRoster(roster => applySubagentRemoved(roster, subagent_id));
      invalidateExact(keys.subagentBranch(workspaceId, sessionId), "session subagent branch");
      invalidateExact(keys.subagents(workspaceId, sessionId), "session subagents");
    };

    let usageTimer: ReturnType<typeof setTimeout> | undefined;
    const flushUsageChanges = () => {
      usageTimer = undefined;
      refreshUsage();
    };
    const usageChangedListener: EventListener = () => {
      if (usageTimer !== undefined) clearTimeout(usageTimer);
      usageTimer = setTimeout(flushUsageChanges, 250);
    };
    let detach: () => void;
    try {
      // The moment the stream drops, held roster rows are unconfirmed (no tick,
      // no pulse) until the next subscription's snapshot confirms them.
      const handleError = (event: Event) => {
        if (queryClient.getQueryData(subagentRosterKey))
          updateSubagentRoster(markSubagentRosterStale);
        handlers.error(event);
      };
      detach = attachSessionStreamSource(source, handleError, {
        commandsChanged: commandsChangedListener,
        usageChanged: usageChangedListener,
        degraded: degradedListener,
        delta: deltaListener,
        goalSnapshot: goalSnapshotListener,
        snapshot: snapshotListener,
        subagentsSnapshot: subagentsSnapshotListener,
        subagentUpdated: subagentUpdatedListener,
        subagentRemoved: subagentRemovedListener,
        terminal: terminalListener,
      });
    } catch (error) {
      try {
        source.close();
      } catch (closeError) {
        console.error("Failed to close rejected session stream", closeError);
      }
      throw error;
    }

    return (reason: string) => {
      if (usageTimer !== undefined) {
        clearTimeout(usageTimer);
        flushUsageChanges();
      }
      detach();
      source.onmessage = null;
      source.onerror = null;
      try {
        source.close();
      } catch (error) {
        console.error("Failed to close session stream", error);
      }
      recordSessionDebugEvent(SESSION_DEBUG_EVENTS.sseClose, {
        cursor: readCursor(),
        reason,
        session_id: sessionId,
        workspace_id: workspaceId,
      });
    };
  };

  return {
    applyFrames,
    applyTerminal,
    invalidateClarifications: () =>
      invalidateExact(keys.clarifications(workspaceId, sessionId), "clarifications"),
    invalidateMCP: () => {
      void queryClient
        .invalidateQueries(
          { queryKey: keys.mcp(workspaceId, sessionId), exact: true },
          { cancelRefetch: false }
        )
        .catch(error => reportInvalidationFailure("session MCP", error));
    },
    applyMoveEvents: events =>
      applySessionMoveEventsToCache(queryClient, workspaceId, sessionId, events, computerId),
    invalidateCommands: () =>
      invalidateExact(keys.commands(workspaceId, sessionId), "session commands"),
    invalidateGoal: () => invalidateExact(keys.goal(workspaceId, sessionId), "session Goal"),
    invalidateSessionSurfaces,
    openStream,
    recordApplyFailure: (frame, error) => {
      recordSessionDebugEvent(SESSION_DEBUG_EVENTS.transcriptApplyFailed, {
        cursor: readCursor(),
        error: formatSessionDebugError(error),
        frame: frame.kind,
        sequence: frame.cursor,
        session_id: sessionId,
        workspace_id: workspaceId,
      });
    },
    recordReconnect: (attempt, delayMs, error) => {
      recordSessionDebugEvent(SESSION_DEBUG_EVENTS.sseReconnect, {
        attempt,
        cursor: readCursor(),
        delay_ms: delayMs,
        ...(error === undefined ? {} : { error: formatSessionDebugError(error) }),
        session_id: sessionId,
        workspace_id: workspaceId,
      });
    },
    recordTranscriptFailure: (error, options) => {
      recordSessionDebugEvent(SESSION_DEBUG_EVENTS.transcriptFetchFailed, {
        cursor: readCursor(),
        error: formatSessionDebugError(error),
        ...(options.recovery ? { recovery: true } : {}),
        ...(options.sessionState === undefined ? {} : { session_state: options.sessionState }),
        session_id: sessionId,
        workspace_id: workspaceId,
      });
    },
    refreshTranscript,
  };
}
