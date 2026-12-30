import {
  nextTranscriptPageParam,
  transcriptPageFromResponse,
  transcriptPageMatchesFence,
  type TranscriptPageParam,
  transcriptPageRequest,
} from "@compozy/client-core";
import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/transcript_status";
import type { ComputerId } from "@/lib/computer-scope";
import {
  infiniteQueryOptions,
  type InfiniteData,
  type QueryClient,
  type QueryKey,
} from "@tanstack/react-query";

import { fetchSessionInheritedTranscript } from "../adapters/session-api";
import { SessionApiError } from "../adapters/session-api-errors";
import type { SessionPayload } from "../types";
import { sessionKeys } from "./query-keys";
import { pruneInactiveSessionTranscripts } from "./session-cache-bounds";
import { sessionOriginKind } from "./session-origin";
import { SESSION_HEAVY_CACHE_POLICY } from "./session-query-policy";

/** Inherited entries per page: the tail first, older pages on demand. */
export const INHERITED_TRANSCRIPT_PAGE_LIMIT = 50;

/**
 * What a derived child shows of the conversation it inherited (#1885 C). The
 * displayed rows are read from the source through the derive cut; what the
 * agent received is the bounded replay (or the native clone), so the two are
 * worded apart and never inferred from each other.
 */
export interface SessionInheritedView {
  /** The derived child: the inherited read is addressed through it. */
  sessionId: string;
  workspaceId: string;
  /** Collapsed sentence: `Earlier conversation · 42 messages`. */
  label: string;
  /** What the agent got: `The agent gets the last 30 of 42 messages.`; `null` when unrecorded. */
  agentLine: string | null;
  /** The agent holds a native copy of the source, not the replayed carry. */
  nativeClone: boolean;
  /**
   * A moved copy over the transcript budget: `{n} earlier items were not copied.` (`_uiux.md` S7).
   * Its rows come from the copy itself, so the block always loads.
   */
  notCopiedLine?: string | null;
  /** The copy holds no entry: every earlier item was left out, so the rows read empty. */
  nothingCopied?: boolean;
  replacement?: boolean;
}

type SessionDerivation = NonNullable<SessionPayload["derivation"]>;

function messages(count: number, locale: Locale): string {
  return count === 1
    ? m.transcript_status_1_message({}, { locale })
    : m.transcript_status_value_messages({ value: count.toLocaleString(locale) }, { locale });
}

function nonNegative(value: number | null | undefined): number | null {
  return typeof value === "number" && Number.isFinite(value) && value >= 0 ? value : null;
}

function isNativeClone(derivation: SessionDerivation): boolean {
  return derivation.seed === "native_fork" && derivation.native_state !== "failed";
}

function agentLine(derivation: SessionDerivation, locale: Locale): string | null {
  if (isNativeClone(derivation))
    return m.transcript_status_the_agent_continues_from_its_own_copy_of({}, { locale });
  const received = nonNegative(derivation.replay_message_count);
  if (received === null) return null;
  const total = received + (nonNegative(derivation.replay_omitted_count) ?? 0);
  if (total === 0) return null;
  if (received < total) {
    return m.transcript_status_the_agent_gets_the_last_value_of_detail1(
      {
        value: received.toLocaleString(locale),
        detail1: messages(total, locale),
      },
      { locale }
    );
  }
  return received === 1
    ? m.transcript_status_the_agent_gets_this_message({}, { locale })
    : m.transcript_status_the_agent_gets_all_value(
        { value: messages(received, locale) },
        { locale }
      );
}

function items(count: number, locale: Locale): string {
  return count === 1
    ? m.transcript_status_1_earlier_item_was({}, { locale })
    : m.transcript_status_value_earlier_items_were(
        { value: count.toLocaleString(locale) },
        { locale }
      );
}

/**
 * The earlier conversation of a moved copy: target registration writes `derivation.kind = "move"`
 * and the transcript the move copied into this session. Only `copy_omitted_count` counts what the
 * copy left out to stay within the transcript budget. The replay counts describe what the agent
 * received, so they never feed the "not copied" line.
 */
function movedInheritedView(
  session: SessionPayload,
  derivation: SessionDerivation,
  workspaceId: string,
  locale: Locale
): SessionInheritedView | null {
  const count = nonNegative(derivation.inherited_message_count);
  const omitted = nonNegative(derivation.copy_omitted_count) ?? 0;
  // A really empty conversation shows nothing. A copy that fit no entry still says what it left out.
  if (count === 0 && omitted === 0) return null;
  return {
    sessionId: session.id,
    workspaceId,
    label:
      count === null || count === 0
        ? m.transcript_status_earlier_conversation({}, { locale })
        : m.transcript_status_earlier_conversation_value(
            { value: messages(count, locale) },
            { locale }
          ),
    agentLine: agentLine(derivation, locale),
    nativeClone: false,
    notCopiedLine:
      omitted > 0
        ? m.transcript_status_value_not_copied({ value: items(omitted, locale) }, { locale })
        : null,
    nothingCopied: count === 0,
  };
}

/**
 * The inherited block of a continued, forked or moved session, or `null` for every other
 * session and for a derive that carried nothing (a fork cut before any message).
 * A derive recorded before the count existed still shows the block, uncounted.
 */
export function sessionInheritedView(
  session: SessionPayload,
  workspaceId: string,
  locale: Locale = getLocale()
): SessionInheritedView | null {
  const derivation = session.derivation;
  if (derivation?.kind === "move")
    return movedInheritedView(session, derivation, workspaceId, locale);
  if (sessionOriginKind(session) === null || !derivation) return null;
  const count = nonNegative(derivation.inherited_message_count);
  const replacement = derivation.replace_source === true;
  if (count === 0 && !replacement) return null;
  return {
    sessionId: session.id,
    workspaceId,
    label:
      replacement || count === null
        ? m.transcript_status_earlier_conversation({}, { locale })
        : m.transcript_status_earlier_conversation_value(
            { value: messages(count, locale) },
            { locale }
          ),
    ...(replacement ? { replacement: true } : {}),
    agentLine: agentLine(derivation, locale),
    nativeClone: isNativeClone(derivation),
  };
}

/**
 * The source is gone for this reader: deleted, archived, moved, rewound or
 * cleared past the cut, or outside the reader's scope. The daemon answers 404
 * (`inherited_transcript_unavailable`); a refused scope answers 403.
 */
export function isInheritedTranscriptUnavailable(error: unknown): boolean {
  return error instanceof SessionApiError && (error.status === 404 || error.status === 403);
}

/** The denial belongs to the cached range, not only the last request's error. */
export function isCachedInheritedTranscriptUnavailable(data: unknown): boolean {
  return (
    typeof data === "object" &&
    data !== null &&
    "sourceUnavailable" in data &&
    data.sourceUnavailable === true
  );
}

function retainInheritedTranscriptDenial(client: QueryClient, queryKey: QueryKey): void {
  const state = client.getQueryState<InfiniteData<unknown>>(queryKey);
  const data = state?.data;
  if (!state || !data?.pages.length || isCachedInheritedTranscriptUnavailable(data)) return;
  // Keep the same data timestamp, rows and page params. A successful infinite-query
  // refetch replaces this object and clears the marker; a subsequent error does not.
  client.setQueryData(
    queryKey,
    { ...data, sourceUnavailable: true },
    { updatedAt: state.dataUpdatedAt }
  );
}

/**
 * The inherited range as an infinite query: the head page is the newest
 * entries before the cut, older pages continue by `before_sequence`. The range
 * never grows, so nothing refetches it on focus; a source that moved under an
 * older page fails that page instead of mixing two histories.
 */
export function sessionInheritedTranscriptOptions(
  workspaceId: string,
  sessionId: string,
  computerId?: ComputerId,
  locale: Locale = getLocale()
) {
  const queryKey = sessionKeys.forComputer(computerId).inheritedTranscript(workspaceId, sessionId);
  return infiniteQueryOptions({
    queryKey,
    queryFn: async ({ client, pageParam, signal }) => {
      const response = await fetchSessionInheritedTranscript(
        workspaceId,
        sessionId,
        { ...transcriptPageRequest(pageParam), limit: INHERITED_TRANSCRIPT_PAGE_LIMIT },
        signal,
        computerId
      ).catch(error => {
        if (!signal.aborted && isInheritedTranscriptUnavailable(error)) {
          retainInheritedTranscriptDenial(client, queryKey);
        }
        throw error;
      });
      if (!transcriptPageMatchesFence(response, pageParam)) {
        throw new Error(
          m.transcript_status_the_source_conversation_changed_while_loading_earlier_messages(
            {},
            { locale }
          )
        );
      }
      if (pageParam === undefined) pruneInactiveSessionTranscripts(client, queryKey);
      return transcriptPageFromResponse(response);
    },
    initialPageParam: undefined as TranscriptPageParam,
    getNextPageParam: nextTranscriptPageParam,
    retry: false,
    staleTime: Number.POSITIVE_INFINITY,
    refetchOnWindowFocus: false,
    ...SESSION_HEAVY_CACHE_POLICY,
    enabled: sessionId !== "",
  });
}
