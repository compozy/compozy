"use client";

import { useQueryClient, type QueryClient } from "@tanstack/react-query";
import { useEffect } from "react";

import { normalizeComputerId, type ComputerId } from "@/lib/computer-scope";
import type { StreamEventSource } from "@/lib/ticketed-event-source";

import {
  parseTerminalCatalogEvent,
  reconcileTerminalCatalog,
  reconcileTerminalProfileSnapshot,
  TerminalCatalogProtocolError,
  terminalCatalogStreamPath,
  TERMINAL_INPUT_CHANGED_EVENT,
  TERMINAL_STREAM_EVENTS,
} from "../lib/terminal-catalog-stream";
import { terminalKeys } from "../lib/query-keys";
import { trackTerminalCatalogSource } from "../lib/terminal-catalog-live";
import {
  acquireCatalogStreamLease,
  defaultEventSourceFactory,
  factoryIdentity,
} from "@/lib/catalog-stream-lease";
import {
  applyTerminalRecordingEvent,
  clearTerminalRecordingsForProfile,
  dropTerminalRecording,
  parseTerminalRecordingEvent,
  type TerminalRecordingMap,
} from "../lib/terminal-recording-state";
import type { TerminalInfo } from "../types";

export type TerminalCatalogEventSourceFactory = (url: string) => StreamEventSource;

export interface UseTerminalCatalogStreamOptions {
  workspaceId: string;
  /** The profile these terminals belong to, as the catalog key spells it. */
  profileKey: string;
  computerId?: ComputerId;
  /** Reads the labeled aggregate without treating its cache key as a profile name. */
  allProfiles?: boolean;
  /** Concrete owners subscribed into the aggregate cache. */
  profiles?: readonly string[];
  enabled?: boolean;
  /** Test seam; the ticketed browser source is the default. */
  eventSourceFactory?: TerminalCatalogEventSourceFactory;
}

function normalizeTerminalProfiles(profiles: readonly string[]): string[] {
  const normalized = new Set<string>();
  for (const profile of profiles) {
    const value = profile.trim();
    if (value !== "") normalized.add(value);
  }
  return [...normalized].sort();
}

/**
 * Opens one catalog stream for one scope.
 *
 * Everything the stream writes is addressed to the key captured here, so a
 * frame that arrives after a profile switch — the socket is closing, but the
 * last event is already in the task queue — lands on the scope it was read
 * under and is then thrown away with that cache entry, rather than being merged
 * into the scope now on screen.
 */
function openTerminalCatalogStream(
  queryClient: QueryClient,
  workspaceId: string,
  profileKey: string,
  streamProfile: string,
  aggregate: boolean,
  eventSourceFactory: TerminalCatalogEventSourceFactory,
  computerId?: ComputerId
): () => void {
  const keys = terminalKeys.forComputer(computerId);
  const queryKey = keys.catalog({ workspaceId, profileKey });
  const inputQueryKey = keys.inputRequests({ workspaceId, profileKey });
  const recordingsKey = keys.recordings({ workspaceId, profileKey });
  // Several owners share an aggregate scope, so one open source does not cover it.
  const live = aggregate ? null : trackTerminalCatalogSource(inputQueryKey);
  let closed = false;
  const refreshInputRequests = () => {
    void queryClient.invalidateQueries({ queryKey: inputQueryKey, exact: true });
  };
  const refreshFromREST = () => {
    void queryClient.invalidateQueries({ queryKey, exact: true });
    refreshInputRequests();
  };
  const dropRecordingsForStream = () => {
    queryClient.setQueryData<TerminalRecordingMap>(recordingsKey, current =>
      clearTerminalRecordingsForProfile(current ?? {}, streamProfile, aggregate)
    );
  };

  const handleFrame = (name: string): EventListener => {
    return event => {
      if (closed) return;
      if (!(event instanceof MessageEvent) || typeof event.data !== "string") return;
      let raw: unknown;
      try {
        raw = JSON.parse(event.data);
      } catch {
        refreshFromREST();
        return;
      }
      const recording = parseTerminalRecordingEvent(name, raw);
      if (recording) {
        queryClient.setQueryData<TerminalRecordingMap>(recordingsKey, current =>
          applyTerminalRecordingEvent(current ?? {}, recording, {
            workspaceId,
            streamProfile,
            aggregate,
          })
        );
        return;
      }
      let parsed: ReturnType<typeof parseTerminalCatalogEvent>;
      try {
        parsed = parseTerminalCatalogEvent(name, raw);
      } catch (error) {
        if (!(error instanceof TerminalCatalogProtocolError)) throw error;
        refreshFromREST();
        return;
      }
      if (!parsed) return;
      // A REST read started before this frame may still contain a running
      // terminal. Cancel it before applying the live write so its late response
      // cannot replace the newer catalog (including other aggregate owners).
      void queryClient.cancelQueries({ queryKey, exact: true });
      if (parsed.name === "terminal.snapshot") {
        dropRecordingsForStream();
        // The daemon also sends a snapshot in place of frames that it no longer holds, and the
        // snapshot has no requests.
        refreshInputRequests();
      } else if (parsed.name === "terminal.closed") {
        queryClient.setQueryData<TerminalRecordingMap>(recordingsKey, current =>
          dropTerminalRecording(current ?? {}, parsed.terminalId)
        );
      }
      queryClient.setQueryData<TerminalInfo[]>(queryKey, current => {
        if (aggregate && parsed.name === "terminal.snapshot") {
          return reconcileTerminalProfileSnapshot(current, streamProfile, parsed.terminals);
        }
        return reconcileTerminalCatalog(current, parsed);
      });
    };
  };

  // A reconnect may have missed a stop, so this stream's live map is dropped.
  // The daemon then emits `terminal.recording_started` for each still-active
  // recording after the snapshot or replay. The terminal list rereads from REST.
  const handleOpen: EventListener = () => {
    if (closed) return;
    live?.opened();
    dropRecordingsForStream();
    refreshFromREST();
  };

  const handleInputChanged: EventListener = () => {
    if (!closed) refreshInputRequests();
  };
  const listeners: { name: string; listener: EventListener }[] = [
    ...TERMINAL_STREAM_EVENTS.map(name => ({ name, listener: handleFrame(name) })),
    { name: TERMINAL_INPUT_CHANGED_EVENT, listener: handleInputChanged },
  ];
  const source = eventSourceFactory(
    terminalCatalogStreamPath(workspaceId, streamProfile, computerId)
  );
  // The source tears its listeners down before a retry, but always calls `onerror` first.
  source.onerror = () => live?.closed();
  const detach = () => {
    live?.closed();
    source.onerror = null;
    source.removeEventListener("open", handleOpen);
    for (const entry of listeners) {
      source.removeEventListener(entry.name, entry.listener);
    }
  };
  try {
    source.addEventListener("open", handleOpen);
    for (const entry of listeners) {
      source.addEventListener(entry.name, entry.listener);
    }
  } catch (error) {
    detach();
    source.close();
    throw error;
  }

  return () => {
    closed = true;
    detach();
    source.close();
  };
}

/**
 * Keeps the terminal list live without attaching to any terminal.
 *
 * Only an open pane holds a WebSocket, so the tab strip, the dock badge and the
 * list would otherwise be as old as the last read. Exactly one subscription
 * exists per `(queryClient, workspace, profile, factory)`: extra hook
 * instances share that source, switching scope closes it only after the last
 * subscriber leaves, and a closed source's frames are ignored so a late event
 * can never write into the scope that replaced it.
 */
export function useTerminalCatalogStream({
  workspaceId,
  profileKey,
  computerId,
  allProfiles = false,
  profiles = [],
  enabled = true,
  eventSourceFactory,
}: UseTerminalCatalogStreamOptions): void {
  const queryClient = useQueryClient();
  const normalizedComputerId = normalizeComputerId(computerId);
  const streamProfiles = allProfiles ? normalizeTerminalProfiles(profiles) : [profileKey];
  const streamProfileSignature = JSON.stringify(streamProfiles);
  const canConnect =
    enabled &&
    workspaceId.trim() !== "" &&
    typeof window !== "undefined" &&
    (eventSourceFactory !== undefined || typeof EventSource !== "undefined") &&
    streamProfiles.length > 0;

  useEffect(() => {
    if (!canConnect) return undefined;
    const factory = eventSourceFactory ?? defaultEventSourceFactory;
    const leaseKey = JSON.stringify({
      computerId: normalizedComputerId,
      workspaceId,
      profileKey,
      allProfiles,
      streamProfileSignature,
      factoryId: factoryIdentity(factory),
    });
    return acquireCatalogStreamLease(queryClient, leaseKey, () => {
      const concreteProfiles = JSON.parse(streamProfileSignature) as string[];
      const cleanups = concreteProfiles.map(streamProfile =>
        openTerminalCatalogStream(
          queryClient,
          workspaceId,
          profileKey,
          streamProfile,
          allProfiles,
          factory,
          normalizedComputerId
        )
      );
      return () => {
        for (const cleanup of cleanups) cleanup();
      };
    });
  }, [
    allProfiles,
    canConnect,
    eventSourceFactory,
    normalizedComputerId,
    profileKey,
    queryClient,
    streamProfileSignature,
    workspaceId,
  ]);
}
