import { useQuery, type UseQueryResult } from "@tanstack/react-query";
import { useSelector } from "@xstate/store-react";
import { useState } from "react";

import { useDebouncedValue } from "@/hooks/use-debounced-input";
import type { ComputerId } from "@/lib/computer-scope";

import {
  isSessionSearchMatchGone,
  sessionSearchPreviewOptions,
} from "../lib/session-search-preview-options";
import { sessionSearchRemovalStore } from "../lib/session-search-removal";
import { distinctNeedles } from "../lib/session-search-text";
import type {
  SessionSearchMatch,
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
  /** Absent when the title matched: the preview starts at the first match. */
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
  /** Where the message is in the matches, from 1. `null` outside them. */
  readonly position: number | null;
  readonly matchCount: number;
  /** No match comes before the message. */
  readonly first: boolean;
  /** The matches that the buttons go through are all the matches. */
  readonly complete: boolean;
  /** Goes to the next match. Absent with fewer than two. */
  readonly next?: () => void;
  /** Goes to the previous match. Absent with fewer than two. */
  readonly previous?: () => void;
}

export interface UseSessionSearchPreviewOptions {
  /** The value of the selected row. */
  readonly selected: string;
  readonly targetOf: (value: string) => SessionSearchPreviewTarget | undefined;
  /** The words to mark, without filters. Empty shows the last messages. */
  readonly words: string;
  /** Only the matches of these authors. `null`: everybody. */
  readonly authors: readonly SessionSearchMatch["author"][] | null;
}

type PreviewRead = Pick<UseQueryResult<SessionSearchPreviewResponse>, "data" | "error">;

const NOTHING: SessionSearchPreviewTarget = { sessionId: "", profile: "" };
const NO_MESSAGES: readonly SessionSearchPreviewMessage[] = [];

function previewRequest(
  { sessionId, profile }: SessionSearchPreviewTarget,
  words: string,
  sequence: number | undefined
): SessionSearchPreviewRequest {
  return {
    session_id: sessionId,
    ...(profile === "" ? {} : { profile }),
    ...(words === "" ? {} : { q: words }),
    ...(sequence === undefined ? {} : { sequence }),
  };
}

function hitTexts(messages: readonly SessionSearchPreviewMessage[]): string[] {
  return messages.flatMap(message =>
    message.segments.flatMap(segment => (segment.hit ? [segment.text] : []))
  );
}

/** The match beside a message. After the last one comes the first one. */
function neighbour(
  matches: readonly SessionSearchPreviewMessage[],
  sequence: number | null,
  delta: 1 | -1
): SessionSearchPreviewMessage | undefined {
  const from = sequence ?? 0;
  return delta === 1
    ? (matches.find(match => match.sequence > from) ?? matches[0])
    : (matches.filter(match => match.sequence < from).at(-1) ?? matches.at(-1));
}

function byAuthors(
  matches: readonly SessionSearchPreviewMessage[],
  authors: UseSessionSearchPreviewOptions["authors"]
): readonly SessionSearchPreviewMessage[] {
  if (authors === null) return matches;
  const wanted = new Set(authors);
  return matches.filter(match => wanted.has(match.author));
}

/**
 * The messages of the last step stay until the next ones come, but only in the same conversation of
 * the same computer, for the same words, and while no removal took a message from it.
 */
function useStepMessages(
  { sessionId, computerId, profile }: SessionSearchPreviewTarget,
  words: string,
  sequence: number | undefined,
  { data, error }: PreviewRead
): readonly SessionSearchPreviewMessage[] | null {
  const removals = useSelector(sessionSearchRemovalStore, state => state.context.count);
  const conversation = JSON.stringify([removals, computerId, profile, sessionId, words]);
  const [held, setHeld] = useState({ conversation: "", messages: NO_MESSAGES });
  if (error !== null) return null;
  if (data === undefined) return held.conversation === conversation ? held.messages : null;
  // Without a sequence, the answer is the end of the conversation and not a step.
  const isStep = sequence !== undefined;
  if (isStep && (held.conversation !== conversation || held.messages !== data.messages)) {
    setHeld({ conversation, messages: data.messages });
  }
  return data.messages;
}

/** Where the preview is in the matches. */
function matchPlace(
  matches: readonly SessionSearchPreviewMessage[],
  sequence: number | null
): Pick<SessionSearchPreviewModel, "sequence" | "position" | "first"> {
  const at = matches.findIndex(match => match.sequence === sequence);
  return {
    sequence,
    position: at < 0 ? null : at + 1,
    first: !matches.some(match => match.sequence < (sequence ?? 0)),
  };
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
  authors,
}: UseSessionSearchPreviewOptions): SessionSearchPreviewModel | null {
  const rested = useDebouncedValue(selected, PREVIEW_REST_MS);
  // The row of an earlier answer is gone, so there is nothing to rest on.
  const value = targetOf(rested) === undefined ? selected : rested;
  const target = targetOf(value);
  const shown = target ?? NOTHING;
  const pickKey = JSON.stringify([
    value,
    shown.computerId,
    shown.profile,
    shown.sessionId,
    shown.sequence,
    words,
  ]);
  const [pick, setPick] = useState<{ key: string; sequence: number } | null>(null);
  const picked = pick?.key === pickKey ? pick.sequence : undefined;

  // The row's own message gives the matches, and they keep their order while the reader steps.
  const base = useQuery(
    sessionSearchPreviewOptions(previewRequest(shown, words, shown.sequence), shown.computerId)
  );
  const found = base.data?.matches ?? NO_MESSAGES;
  const matches = byAuthors(found, authors);
  const sequence = picked ?? shown.sequence ?? matches[0]?.sequence;
  const part = useQuery(
    sessionSearchPreviewOptions(previewRequest(shown, words, sequence), shown.computerId)
  );
  const stepMessages = useStepMessages(shown, words, sequence, part);
  if (target === undefined) return null;

  const messages = stepMessages ?? NO_MESSAGES;
  const step = (delta: 1 | -1) => () => {
    const next = neighbour(matches, sequence ?? null, delta);
    if (next) setPick({ key: pickKey, sequence: next.sequence });
  };
  const total = base.data?.match_count ?? 0;
  return {
    value,
    status: previewStatus(part, stepMessages),
    messages,
    needles: distinctNeedles(hitTexts([...found, ...messages])),
    ...matchPlace(matches, sequence ?? null),
    matchCount: authors ? matches.length : total,
    complete: total <= found.length,
    ...(matches.length < 2 ? {} : { next: step(1), previous: step(-1) }),
  };
}
