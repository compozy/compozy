import { useLocale } from "@compozy/i18n/react";
import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import type { ThreadMessage } from "@assistant-ui/react";
import {
  useInfiniteQuery,
  useQuery,
  useQueryClient,
  type UseInfiniteQueryResult,
} from "@tanstack/react-query";
import { useEffect, useRef } from "react";
import type { ComputerId } from "@/lib/computer-scope";

import {
  isCachedInheritedTranscriptUnavailable,
  isInheritedTranscriptUnavailable,
  sessionInheritedTranscriptOptions,
  sessionInheritedView,
  type SessionInheritedView,
} from "../lib/session-inherited-transcript";
import { sessionDetailOptions } from "../lib/query-options";
import { sessionKeys } from "../lib/query-keys";
import { hasSessionReadDenial, sessionDeniedReadHashes } from "../lib/session-read-denials";
import { sessionOriginKind } from "../lib/session-origin";
import { threadMessagesForTranscript } from "../lib/session-thread-repository";

export type SessionInheritedTranscriptStatus =
  | "idle"
  | "pending"
  | "unavailable"
  | "error"
  | "ready";

export type InheritedOlderStatus = "available" | "loading" | "error" | "unavailable" | "exhausted";

export interface SessionInheritedTranscriptState {
  status: SessionInheritedTranscriptStatus;
  /** Oldest first, read-only: the source's rows through the cut, never the child's. */
  messages: readonly ThreadMessage[];
  /** Loaded rows survive transient paging errors and confirmed source loss. */
  olderStatus: InheritedOlderStatus;
  /** Cached pagination boundary, preserved even when a refresh is denied. */
  rangeExhausted: boolean;
  loadOlder: () => void;
  retry: () => void;
}

const NO_MESSAGES: readonly ThreadMessage[] = [];

function inheritedOlderStatus(
  query: Pick<
    UseInfiniteQueryResult,
    "data" | "error" | "isError" | "isFetchNextPageError" | "isFetchingNextPage" | "hasNextPage"
  >,
  loaded: boolean
): InheritedOlderStatus {
  // A failed first-page refetch retains cached rows just like a failed older page.
  // Any confirmed source loss revokes speech and pagination, regardless of fetch direction.
  if (
    loaded &&
    (isCachedInheritedTranscriptUnavailable(query.data) ||
      (query.isError && isInheritedTranscriptUnavailable(query.error)))
  ) {
    return "unavailable";
  }
  if (query.isFetchingNextPage) return "loading";
  if (loaded && query.isFetchNextPageError) return "error";
  return query.hasNextPage ? "available" : "exhausted";
}

/** Disablement alone does not abort a read already underway. Keep shared active reads intact. */
function useCancelInactiveInheritedRead(
  workspaceId: string,
  sessionId: string,
  computerId: ComputerId,
  kind: "transcript" | "detail",
  disabled: boolean
) {
  const client = useQueryClient();
  const enabledRead = useRef<string | null>(null);
  useEffect(() => {
    const keys = sessionKeys.forComputer(computerId);
    const queryKey =
      kind === "transcript"
        ? keys.inheritedTranscript(workspaceId, sessionId)
        : keys.detail(workspaceId, sessionId);
    const query = client.getQueryCache().find({ queryKey, exact: true });
    const previous = enabledRead.current;
    enabledRead.current = !disabled ? (query?.queryHash ?? null) : null;
    if (
      disabled &&
      query &&
      previous === query.queryHash &&
      !query.isActive() &&
      query.state.fetchStatus !== "idle"
    ) {
      void client.cancelQueries({ queryKey, exact: true }, { revert: true });
    }
  }, [client, computerId, disabled, kind, sessionId, workspaceId]);
}

/**
 * The inherited block's read: nothing is requested until the operator expands
 * it, then the tail page loads and older pages follow on demand (#1885 C3).
 */
export function useSessionInheritedTranscript(
  view: SessionInheritedView,
  expanded: boolean
): SessionInheritedTranscriptState {
  const locale = useLocale();

  const computerId = useCurrentComputerId();
  const query = useInfiniteQuery({
    ...sessionInheritedTranscriptOptions(view.workspaceId, view.sessionId, computerId, locale),
    enabled: expanded && view.sessionId !== "",
  });
  useCancelInactiveInheritedRead(
    view.workspaceId,
    view.sessionId,
    computerId,
    "transcript",
    !expanded
  );
  const loaded = query.data !== undefined && query.data.pages.length > 0;
  let status: SessionInheritedTranscriptStatus = "idle";
  if (loaded) status = "ready";
  else if (query.isError) {
    status = isInheritedTranscriptUnavailable(query.error) ? "unavailable" : "error";
  } else if (expanded) status = "pending";
  const olderStatus = inheritedOlderStatus(query, loaded);
  const messages = loaded ? threadMessagesForTranscript(query.data, locale) : NO_MESSAGES;
  return {
    status,
    messages,
    olderStatus,
    rangeExhausted: loaded && !query.hasNextPage,
    loadOlder: () => {
      if (expanded && (olderStatus === "available" || olderStatus === "error")) {
        void query.fetchNextPage();
      }
    },
    retry: () => {
      if (expanded) void query.refetch();
    },
  };
}

export type InheritedPredecessorMode = "discover" | "cached" | "idle";

export function useSessionInheritedPredecessor(
  workspaceId: string,
  sourceSessionId: string,
  mode: InheritedPredecessorMode
) {
  const locale = useLocale();

  const computerId = useCurrentComputerId();
  const client = useQueryClient();
  const options = sessionDetailOptions(workspaceId, sourceSessionId, computerId);
  const source = useQuery({
    ...options,
    enabled: mode === "discover",
    retry: false,
    refetchInterval: false,
  });
  useCancelInactiveInheritedRead(
    workspaceId,
    sourceSessionId,
    computerId,
    "detail",
    mode !== "discover"
  );
  useEffect(() => {
    sessionDeniedReadHashes(client);
  }, [client]);
  if (mode === "idle") return { status: "idle" } as const;
  if (
    (source.isError && isInheritedTranscriptUnavailable(source.error)) ||
    hasSessionReadDenial(client, options.queryKey)
  ) {
    return { status: "unavailable" } as const;
  }
  if (mode === "discover" && source.isError) {
    return { status: "error", retry: () => void source.refetch() } as const;
  }
  // A denied outer range may retain an already read predecessor, never discover one.
  if (!source.data) {
    return mode === "cached" ? ({ status: "idle" } as const) : ({ status: "pending" } as const);
  }
  const predecessorId = source.data.derivation?.source_session_id;
  if (!predecessorId || sessionOriginKind(source.data) === null) {
    return { status: "idle" } as const;
  }
  const inherited =
    source.data.derivation?.inherited_message_count === 0
      ? null
      : sessionInheritedView(source.data, workspaceId, locale);
  return inherited
    ? ({ status: "ready", inherited, predecessorId } as const)
    : ({ status: "skip", predecessorId } as const);
}
