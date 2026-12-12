"use client";

import { useQueryClient, type QueryClient } from "@tanstack/react-query";
import { useEffect } from "react";

import { createStreamEventSource, type StreamEventSource } from "@/lib/ticketed-event-source";

import { providerUsageStreamPath } from "../adapters/provider-usage-api";
import { providerUsageKeys } from "../lib/query-keys";

export type ProviderUsageEventSourceFactory = (url: string) => StreamEventSource;

export const PROVIDER_USAGE_STREAM_EVENTS = ["ready", "provider_usage_changed"] as const;

// Cap the wait from the first queued change, even if more frames keep arriving.
const WARM_READ_MAX_WAIT_MS = 5_000;

export interface UseProviderUsageStreamOptions {
  enabled?: boolean;
  /** Test seam; the ticketed browser source is the default. */
  eventSourceFactory?: ProviderUsageEventSourceFactory;
}

function defaultEventSourceFactory(url: string): StreamEventSource {
  return createStreamEventSource(url, { transport: "websocket" });
}

interface StreamLease {
  refs: number;
  cleanup: () => void;
}

const leasesByClient = new WeakMap<QueryClient, Map<string, StreamLease>>();

/** The tray, the popover, and the Usage app share one source per profile. */
function acquireStreamLease(
  queryClient: QueryClient,
  key: string,
  open: () => () => void
): () => void {
  let byKey = leasesByClient.get(queryClient);
  if (!byKey) {
    byKey = new Map();
    leasesByClient.set(queryClient, byKey);
  }
  let lease = byKey.get(key);
  if (!lease) {
    lease = { refs: 0, cleanup: open() };
    byKey.set(key, lease);
  }
  lease.refs += 1;
  const owned = lease;
  const scope = byKey;
  return () => {
    owned.refs -= 1;
    if (owned.refs === 0) {
      owned.cleanup();
      scope.delete(key);
    }
  };
}

/**
 * Frames carry only `{revision, boot_id}`; the envelope is always re-read.
 * A warm reconnect supersedes a possibly stuck read and its queued follow-up.
 * Changes and cold starts join the active read, then reread once to cover
 * frames that may have arrived after the daemon took its snapshot.
 */
function openProviderUsageStream(
  queryClient: QueryClient,
  profile: string,
  factory: ProviderUsageEventSourceFactory
): () => void {
  const filter = { queryKey: providerUsageKeys.envelope(profile), exact: true };
  let closed = false;
  let pending: Promise<void> | undefined;
  let timeout: ReturnType<typeof setTimeout> | undefined;
  const clearFollowup = () => {
    pending = undefined;
    clearTimeout(timeout);
    timeout = undefined;
  };
  const reread: EventListener = event => {
    if (closed) return;
    const state = queryClient.getQueryState(filter.queryKey);
    if (state?.fetchStatus !== "fetching" || (event.type === "ready" && state.data !== undefined)) {
      clearFollowup();
      void queryClient.invalidateQueries(filter);
      return;
    }
    if (pending) return;
    const joined = queryClient.invalidateQueries(filter, { cancelRefetch: false });
    pending = joined;
    const followup = (cancelRefetch: boolean) => {
      if (pending !== joined) return;
      clearFollowup();
      void queryClient.invalidateQueries(filter, { cancelRefetch });
    };
    if (state.data !== undefined) {
      timeout = setTimeout(() => followup(true), WARM_READ_MAX_WAIT_MS);
    }
    void joined.then(() => followup(false));
  };
  const source = factory(providerUsageStreamPath(profile));
  for (const name of PROVIDER_USAGE_STREAM_EVENTS) source.addEventListener(name, reread);
  return () => {
    closed = true;
    clearFollowup();
    for (const name of PROVIDER_USAGE_STREAM_EVENTS) source.removeEventListener(name, reread);
    source.close();
  };
}

/** Keeps the profile's usage envelope live from `GET /api/provider-usage/stream`. */
export function useProviderUsageStream(
  profile: string,
  { enabled = true, eventSourceFactory }: UseProviderUsageStreamOptions = {}
): void {
  const queryClient = useQueryClient();
  const scoped = profile.trim();
  const canConnect =
    enabled &&
    scoped !== "" &&
    typeof window !== "undefined" &&
    (eventSourceFactory !== undefined || typeof EventSource !== "undefined");

  useEffect(() => {
    if (!canConnect) return undefined;
    if (eventSourceFactory) return openProviderUsageStream(queryClient, scoped, eventSourceFactory);
    return acquireStreamLease(queryClient, scoped, () =>
      openProviderUsageStream(queryClient, scoped, defaultEventSourceFactory)
    );
  }, [canConnect, eventSourceFactory, queryClient, scoped]);
}
