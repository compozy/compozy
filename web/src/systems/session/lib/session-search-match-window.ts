import type { SessionSearchPreviewResponse } from "../types";

/** A part of the matches of one conversation, with the number of matches before it and in all. */
export type SessionSearchMatchWindow = Pick<
  SessionSearchPreviewResponse,
  "matches" | "match_offset" | "match_count"
>;

/** Where a step goes. */
export interface SessionSearchMatchStep {
  readonly sequence: number;
  /**
   * The step goes on to this end of the conversation, and its matches are not here yet. The
   * sequence is the one of the match that the step leaves.
   */
  readonly wrap?: "first" | "last";
}

export function hasMatchAt(
  window: SessionSearchMatchWindow | undefined,
  sequence: number | undefined
): boolean {
  return window?.matches.some(match => match.sequence === sequence) ?? false;
}

/** Where a message is in all the matches. The position starts at 1, and is `null` outside them. */
export function matchPlace(
  { matches, match_offset: offset }: SessionSearchMatchWindow,
  sequence: number | undefined
): { sequence: number | null; position: number | null; first: boolean } {
  const at = matches.findIndex(match => match.sequence === sequence);
  return {
    sequence: sequence ?? null,
    position: at < 0 ? null : offset + at + 1,
    first: offset === 0 && !matches.some(match => match.sequence < (sequence ?? 0)),
  };
}

/**
 * The match beside a message. After the last match of the conversation comes the first one, and
 * before the first one comes the last one. Absent at the end of a window that is not an end of the
 * conversation: the window around the message is on its way.
 */
export function matchStep(
  { matches, match_offset: offset, match_count: count }: SessionSearchMatchWindow,
  from: number,
  delta: 1 | -1
): SessionSearchMatchStep | undefined {
  const forward = delta === 1;
  const beside = forward
    ? matches.find(match => match.sequence > from)
    : matches.filter(match => match.sequence < from).at(-1);
  if (beside) return { sequence: beside.sequence };
  const hasFirst = offset === 0;
  const hasLast = offset + matches.length >= count;
  if (!(forward ? hasLast : hasFirst)) return undefined;
  const wrap = forward ? "first" : "last";
  if (!(forward ? hasFirst : hasLast)) return { sequence: from, wrap };
  const other = forward ? matches[0] : matches.at(-1);
  return other && { sequence: other.sequence };
}
