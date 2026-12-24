import { useQuery, type UseQueryResult } from "@tanstack/react-query";
import { useSelector, useStore } from "@xstate/store-react";
import { useEffect, useState } from "react";

import { useDebouncedValue } from "@/hooks/use-debounced-input";
import type { ComputerId } from "@/lib/computer-scope";

import {
  hasMatchAt,
  matchPlace,
  matchStep,
  type SessionSearchMatchStep,
  type SessionSearchMatchWindow,
} from "../lib/session-search-match-window";
import {
  isSessionSearchMatchGone,
  sessionSearchPreviewOptions,
} from "../lib/session-search-preview-options";
import { sessionSearchRemovalStore } from "../lib/session-search-removal";
import { distinctNeedles } from "../lib/session-search-text";
import { sessionSearchMatchLogic } from "../stores/session-search-match-store";
import type {
  SessionSearchPreviewMessage,
  SessionSearchPreviewRequest,
  SessionSearchPreviewResponse,
} from "../types";

/** The arrows pass over a result faster than this, so a preview reads only where they rest. */
const PREVIEW_REST_MS = 140;

/** The conversation of one result, and the message that the result shows. */
export interface SessionSearchPreviewTarget {
  /** The session that holds the match. It can be a child of the session in the row. */
  readonly sessionId: string;
  readonly computerId?: ComputerId;
  readonly profile: string;
  /** Absent when no message is known: the preview starts at the first match. */
  readonly sequence?: number;
}

export type SessionSearchPreviewStatus = "loading" | "ready" | "gone" | "unavailable";

export interface SessionSearchPreviewModel {
  /** The row that the preview shows. It is the selected row after the selection rests. */
  readonly value: string;
  readonly status: SessionSearchPreviewStatus;
  /** At most five messages, in the order of the conversation. */
  readonly messages: readonly SessionSearchPreviewMessage[];
  /** The texts to mark in the messages. */
  readonly needles: readonly string[];
  /** The message that the preview is at. `null`: the end of the conversation. */
  readonly sequence: number | null;
  /** Where the message is in all the matches, from 1. `null` outside them. */
  readonly position: number | null;
  /** The matches of the complete conversation. */
  readonly matchCount: number;
  /** No match comes before the message. */
  readonly first: boolean;
  /** The operator went to this match. The row did not select it. */
  readonly stepped: boolean;
  /** Goes to the next match. Absent with fewer than two. */
  readonly next?: () => void;
  /** Goes to the previous match. Absent with fewer than two. */
  readonly previous?: () => void;
}

/** What to look for in a conversation. */
interface PreviewQuery {
  /** The words to mark, without filters. Empty shows the last messages. */
  readonly words: string;
  /** Only the matches of these authors. Empty: everybody. */
  readonly from: NonNullable<SessionSearchPreviewRequest["from"]>;
}

export interface UseSessionSearchPreviewOptions extends PreviewQuery {
  /** The value of the selected row. */
  readonly selected: string;
  readonly targetOf: (value: string) => SessionSearchPreviewTarget | undefined;
}

type PreviewRead = Pick<UseQueryResult<SessionSearchPreviewResponse>, "data" | "error">;

/** The conversation that a read is about, or nothing to read. */
const NOTHING: SessionSearchPreviewTarget = { sessionId: "", profile: "" };
const NO_MESSAGES: readonly SessionSearchPreviewMessage[] = [];
const NO_MATCHES: SessionSearchMatchWindow = { matches: [], match_offset: 0, match_count: 0 };

function previewRead(
  { sessionId, computerId, profile }: SessionSearchPreviewTarget,
  { words, from }: PreviewQuery,
  sequence?: number
) {
  const request: SessionSearchPreviewRequest = {
    session_id: sessionId,
    ...(profile === "" ? {} : { profile }),
    ...(words === "" ? {} : { q: words }),
    ...(words === "" || from.length === 0 ? {} : { from }),
    ...(sequence === undefined ? {} : { sequence }),
  };
  return sessionSearchPreviewOptions(request, computerId);
}

function hitTexts(messages: readonly SessionSearchPreviewMessage[]): string[] {
  return messages.flatMap(message =>
    message.segments.flatMap(segment => (segment.hit ? [segment.text] : []))
  );
}

/**
 * An end of the matches of a conversation. A read without a sequence has the first matches and the
 * last messages, and the read around the last message has the last matches.
 */
function useMatchEnd(
  target: SessionSearchPreviewTarget,
  query: PreviewQuery,
  wanted: SessionSearchMatchStep["wrap"]
) {
  const { data: ends, isLoadingError: endsFailed } = useQuery(
    previewRead(wanted ? target : NOTHING, query)
  );
  const lastMessage = wanted === "last" ? ends?.messages.at(-1)?.sequence : undefined;
  const { data: tail, isLoadingError: tailFailed } = useQuery(
    previewRead(lastMessage === undefined ? NOTHING : target, query, lastMessage)
  );
  const end = wanted === "first" ? ends?.matches[0] : tail?.matches.at(-1);
  return { reached: end?.sequence, failed: endsFailed || tailFailed, windows: [ends, tail] };
}

/**
 * The match that the preview is at. It starts at the message of the row, or at the first match. A
 * step to the other end of a long conversation stays where it is until the read of that end comes.
 * When that read fails, the step ends there, and the next one reads the end again.
 */
function useSelectedMatch(shown: SessionSearchPreviewTarget, query: PreviewQuery, key: string) {
  const store = useStore(sessionSearchMatchLogic);
  const pick = useSelector(store, state => state.context.pick);
  const picked = pick?.key === key ? pick : undefined;
  const start = shown.sequence === undefined ? "first" : undefined;
  const { reached, failed, windows } = useMatchEnd(shown, query, picked ? picked.wrap : start);
  const settled = picked?.wrap !== undefined && (reached !== undefined || failed);
  useEffect(() => {
    if (settled) store.trigger.endSettled({ key, sequence: reached });
  }, [settled, key, reached, store]);
  return {
    sequence: reached ?? picked?.sequence ?? shown.sequence,
    windows,
    stepped: picked !== undefined,
    select: (step: SessionSearchMatchStep) => store.trigger.stepped({ pick: { ...step, key } }),
  };
}

/** What stays on screen between two steps. */
interface HeldPreview {
  readonly conversation: string;
  readonly messages: readonly SessionSearchPreviewMessage[] | null;
  readonly window: SessionSearchMatchWindow | undefined;
}

const NOTHING_HELD: HeldPreview = { conversation: "", messages: null, window: undefined };

/**
 * The messages and the matches of the last step stay until the next ones come, but only in the same
 * conversation of the same computer, for the same words and authors, and while no removal took a
 * message from it.
 */
function useHeldPreview(
  { sessionId, computerId, profile }: SessionSearchPreviewTarget,
  { words, from }: PreviewQuery,
  { sequence, windows }: Pick<ReturnType<typeof useSelectedMatch>, "sequence" | "windows">,
  { data, error }: PreviewRead
): Omit<HeldPreview, "conversation"> {
  const removals = useSelector(sessionSearchRemovalStore, state => state.context.count);
  const conversation = JSON.stringify([removals, computerId, profile, sessionId, words, from]);
  const [held, setHeld] = useState(NOTHING_HELD);
  const kept = held.conversation === conversation ? held : NOTHING_HELD;
  const messages = data?.messages ?? kept.messages;
  const window = data ?? [...windows, kept.window].find(entry => hasMatchAt(entry, sequence));
  const changed =
    held.conversation !== conversation || held.messages !== messages || held.window !== window;
  // Without a sequence, the answer is the end of the conversation and not a step.
  if (changed && sequence !== undefined) setHeld({ conversation, messages, window });
  return { messages: error === null ? messages : null, window };
}

function previewStatus(
  { error }: PreviewRead,
  messages: readonly SessionSearchPreviewMessage[] | null
): SessionSearchPreviewStatus {
  if (error !== null) return isSessionSearchMatchGone(error) ? "gone" : "unavailable";
  return messages === null ? "loading" : "ready";
}

/**
 * The conversation beside the results. It follows the selection when the arrows rest on a row, and
 * its own steps go through the matches of that conversation without a move of the selection.
 */
export function useSessionSearchPreview({
  selected,
  targetOf,
  words,
  from,
}: UseSessionSearchPreviewOptions): SessionSearchPreviewModel | null {
  const rested = useDebouncedValue(selected, PREVIEW_REST_MS);
  // The row of an earlier answer is gone, so there is nothing to rest on.
  const value = targetOf(rested) === undefined ? selected : rested;
  const target = targetOf(value);
  const shown = target ?? NOTHING;
  const query = { words, from };
  const { sessionId, computerId, profile } = shown;
  const match = useSelectedMatch(
    shown,
    query,
    JSON.stringify([value, computerId, profile, sessionId, shown.sequence, words, from])
  );
  const { sequence } = match;
  const read = useQuery(previewRead(shown, query, sequence));
  const held = useHeldPreview(shown, query, match, read);
  if (target === undefined) return null;

  const window = held.window ?? NO_MATCHES;
  const messages = held.messages ?? NO_MESSAGES;
  const step = (delta: 1 | -1) => () => {
    const next = matchStep(window, sequence ?? 0, delta);
    if (next) match.select(next);
  };
  return {
    value,
    status: previewStatus(read, held.messages),
    messages,
    needles: distinctNeedles(hitTexts([...window.matches, ...messages])),
    ...matchPlace(window, sequence),
    matchCount: window.match_count,
    stepped: match.stepped,
    ...(window.match_count < 2 ? {} : { next: step(1), previous: step(-1) }),
  };
}
