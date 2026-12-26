import { useLocale } from "@compozy/i18n/react";
import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import type { ThreadMessage } from "@assistant-ui/react";
import { useInfiniteQuery, useQuery } from "@tanstack/react-query";

import {
  isInheritedTranscriptUnavailable,
  sessionInheritedTranscriptOptions,
  sessionInheritedView,
  type SessionInheritedView,
} from "../lib/session-inherited-transcript";
import { sessionDetailOptions } from "../lib/query-options";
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
  loadOlder: () => void;
  retry: () => void;
}

const NO_MESSAGES: readonly ThreadMessage[] = [];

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
  const loaded = query.data !== undefined && query.data.pages.length > 0;
  let status: SessionInheritedTranscriptStatus = "idle";
  if (loaded) status = "ready";
  else if (query.isError) {
    status = isInheritedTranscriptUnavailable(query.error) ? "unavailable" : "error";
  } else if (expanded) status = "pending";
  let olderStatus: InheritedOlderStatus = query.hasNextPage ? "available" : "exhausted";
  // A failed first-page refetch retains cached rows just like a failed older page.
  // Any confirmed source loss revokes speech and pagination, regardless of fetch direction.
  if (loaded && query.isError && isInheritedTranscriptUnavailable(query.error)) {
    olderStatus = "unavailable";
  } else if (query.isFetchingNextPage) olderStatus = "loading";
  else if (loaded && query.isFetchNextPageError) olderStatus = "error";
  const messages = loaded ? threadMessagesForTranscript(query.data, locale) : NO_MESSAGES;
  return {
    status,
    messages,
    olderStatus,
    loadOlder: () => void query.fetchNextPage(),
    retry: () => void query.refetch(),
  };
}

export function useSessionInheritedPredecessor(
  workspaceId: string,
  sourceSessionId: string,
  enabled: boolean
) {
  const locale = useLocale();

  const computerId = useCurrentComputerId();
  const source = useQuery({
    ...sessionDetailOptions(workspaceId, sourceSessionId, computerId),
    enabled,
    retry: false,
    refetchInterval: false,
  });
  if (!enabled) return { status: "idle" } as const;
  if (source.isPending) return { status: "pending" } as const;
  if (source.isError) {
    return isInheritedTranscriptUnavailable(source.error)
      ? ({ status: "unavailable" } as const)
      : ({ status: "error", retry: () => void source.refetch() } as const);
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
