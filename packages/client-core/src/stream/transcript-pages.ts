/**
 * The loaded transcript of one session: pages, live frames, and the resume cursor. Stream frames
 * merge into the newest page by entry position, so a catch-up adds no duplicate and leaves no gap
 * (US-013.AC-2). A frame of another history never merges.
 */
import type { components } from "@compozy/client";

import type { SessionStreamCursor } from "./stream-cursor";
import {
  flattenPageEntries,
  mergeTranscriptEntries,
  normalizeTranscriptPageEntries,
  type TranscriptEntry,
  type TranscriptMessageLike,
} from "./transcript-entries";

type TranscriptSnapshotPayload = components["schemas"]["TranscriptSnapshotPayload"];
type TranscriptDeltaPayload = components["schemas"]["TranscriptDeltaPayload"];

const DEFAULT_TRANSCRIPT_LIMIT = 200;

/** The position of a synthetic entry, which only the client holds: after every daemon entry. */
const SYNTHETIC_ENTRY_START = Number.MAX_SAFE_INTEGER;

export interface OlderTranscriptPageParam {
  beforeSequence: number;
  epoch: number;
  generation: number;
}

/** The newest page has no parameter. */
export type TranscriptPageParam = OlderTranscriptPageParam | undefined;

/** The bounded transcript read of the daemon. */
export interface TranscriptPageResponse<M extends TranscriptMessageLike> extends TranscriptFence {
  entries: TranscriptEntry<M>[];
  has_older: boolean;
  limit: number;
  max_sequence: number;
  next_before_sequence?: number;
}

/** One loaded page. `cursor` is the last stream sequence applied to it. */
export interface TranscriptPage<M extends TranscriptMessageLike> extends TranscriptPageResponse<M> {
  cursor: number;
}

/**
 * The loaded transcript, newest page first: the live stream writes the head page and older pages
 * follow. It has the shape of a TanStack infinite query, so a client can keep it in that cache.
 */
export interface TranscriptPages<M extends TranscriptMessageLike> {
  pages: TranscriptPage<M>[];
  pageParams: unknown[];
}

/**
 * Names one history of a session. A rewind or a clear starts another history. Entries of
 * different histories never merge.
 */
export interface TranscriptFence {
  epoch: number;
  generation: number;
}

export function transcriptPageFromResponse<M extends TranscriptMessageLike>(
  response: TranscriptPageResponse<M>
): TranscriptPage<M> {
  return {
    ...response,
    entries: normalizeTranscriptPageEntries(response.entries),
    cursor: response.max_sequence,
  };
}

export function transcriptPageRequest(pageParam: TranscriptPageParam): {
  before_sequence?: number;
} {
  return pageParam ? { before_sequence: pageParam.beforeSequence } : {};
}

export function nextTranscriptPageParam(
  page: TranscriptFence & { has_older: boolean; next_before_sequence?: number }
): TranscriptPageParam {
  if (!page.has_older || page.next_before_sequence === undefined) {
    return undefined;
  }
  return {
    beforeSequence: page.next_before_sequence,
    epoch: page.epoch,
    generation: page.generation,
  };
}

export function transcriptPageMatchesFence(
  response: TranscriptFence,
  pageParam: TranscriptPageParam
): boolean {
  return (
    pageParam === undefined ||
    (response.epoch === pageParam.epoch && response.generation === pageParam.generation)
  );
}

const flattenedEntriesByData = new WeakMap<object, readonly TranscriptEntry[]>();

export function flattenTranscriptEntries<M extends TranscriptMessageLike>(
  data: TranscriptPages<M> | undefined
): TranscriptEntry<M>[] {
  if (!data || data.pages.length === 0) return [];
  if (data.pages.length === 1) return data.pages[0]!.entries;
  const cached = flattenedEntriesByData.get(data);
  if (cached) return cached as TranscriptEntry<M>[];
  const flattened = flattenPageEntries(data.pages);
  flattenedEntriesByData.set(data, flattened);
  return flattened;
}

/** Reconcile an admitted input without advancing past assistant events still owned by the POST. */
export function reconcileAdmittedPrompt<M extends TranscriptMessageLike>(
  data: TranscriptPages<M> | undefined,
  response: TranscriptPageResponse<M>,
  messageId: string
): TranscriptPages<M> | undefined {
  const head = data?.pages[0];
  if (!data || !head || !transcriptFrameMatches(data, response)) return data;
  const input = response.entries.find(
    entry => entry.message.id === messageId && entry.message.role === "user"
  );
  if (!input) return data;
  return withBoundedTranscriptHead(data, {
    ...head,
    entries: mergeTranscriptEntries(head.entries, [input]),
  });
}

function transcriptFrameMatches<M extends TranscriptMessageLike>(
  data: TranscriptPages<M> | undefined,
  frame: TranscriptFence
): boolean {
  const head = data?.pages[0];
  return !head || (head.epoch === frame.epoch && head.generation === frame.generation);
}

/**
 * The resume point of the live stream: the last applied sequence and its history. The daemon
 * replays only what came after it. Without `epoch` and `generation` the daemon cannot prove that
 * the cursor belongs to the current history, so it answers with a reset snapshot.
 */
export function transcriptStreamCursor<M extends TranscriptMessageLike>(
  data: TranscriptPages<M> | undefined
): SessionStreamCursor {
  const head = data?.pages[0];
  if (!head) return {};
  return {
    afterSequence: head.cursor,
    epoch: head.epoch,
    generation: head.generation,
  };
}

/** A reset snapshot always applies. Any other frame applies only to the history it belongs to. */
export function transcriptFrameCanApply<M extends TranscriptMessageLike>(
  data: TranscriptPages<M> | undefined,
  frame: TranscriptFence & { readonly reset?: boolean }
): boolean {
  return frame.reset ? true : transcriptFrameMatches(data, frame);
}

export function applyTranscriptSnapshot<M extends TranscriptMessageLike>(
  data: TranscriptPages<M> | undefined,
  snapshot: Omit<TranscriptSnapshotPayload, "entries"> & {
    entries: TranscriptEntry<M>[];
  },
  eventCursor: number
): TranscriptPages<M> {
  const existingHead = data?.pages[0];
  const reset = snapshot.reset || !data || !existingHead;
  const entries = reset
    ? normalizeTranscriptPageEntries(snapshot.entries)
    : mergeTranscriptEntries(existingHead.entries, snapshot.entries);
  const head: TranscriptPage<M> = {
    cursor: reset
      ? Math.max(snapshot.max_sequence, eventCursor)
      : Math.max(existingHead?.cursor ?? 0, snapshot.max_sequence, eventCursor),
    entries,
    epoch: snapshot.epoch,
    generation: snapshot.generation,
    has_older: snapshot.has_older,
    limit: existingHead?.limit ?? Math.max(snapshot.entries.length, DEFAULT_TRANSCRIPT_LIMIT),
    max_sequence: reset
      ? snapshot.max_sequence
      : Math.max(existingHead?.max_sequence ?? 0, snapshot.max_sequence),
    ...(snapshot.next_before_sequence === undefined
      ? {}
      : { next_before_sequence: snapshot.next_before_sequence }),
  };

  if (reset) {
    return withBoundedTranscriptHead(undefined, head);
  }
  return withBoundedTranscriptHead(data, head);
}

export function applyTranscriptDelta<M extends TranscriptMessageLike>(
  data: TranscriptPages<M> | undefined,
  delta: Omit<TranscriptDeltaPayload, "entries"> & {
    entries: TranscriptEntry<M>[];
  },
  eventCursor: number
): TranscriptPages<M> {
  const existingHead = data?.pages[0];
  const head: TranscriptPage<M> = {
    cursor: Math.max(existingHead?.cursor ?? 0, delta.cursor, eventCursor),
    entries: mergeTranscriptEntries(existingHead?.entries ?? [], delta.entries),
    epoch: delta.epoch,
    generation: delta.generation,
    has_older: existingHead?.has_older ?? false,
    limit: existingHead?.limit ?? DEFAULT_TRANSCRIPT_LIMIT,
    max_sequence: Math.max(existingHead?.max_sequence ?? 0, delta.max_sequence),
    ...(existingHead?.next_before_sequence === undefined
      ? {}
      : { next_before_sequence: existingHead.next_before_sequence }),
  };

  if (!data) {
    return withBoundedTranscriptHead(undefined, head);
  }
  return withBoundedTranscriptHead(data, head);
}

/**
 * A refetched head page (a mutation's reread, a focus refetch) over a head the
 * live stream already advanced: same fences → the two merge by start sequence
 * and the cursor keeps the stream's position, so an entry the stream applied
 * between the daemon's read and the answer landing is never dropped (the
 * stream will not carry it again); other fences → the reread is a history
 * rewrite and replaces the load, as the live tail states it.
 */
export function reconcileRefetchedTranscriptHead<M extends TranscriptMessageLike>(
  data: TranscriptPages<M> | undefined,
  page: TranscriptPage<M>
): TranscriptPage<M> {
  const existingHead = data?.pages[0];
  if (
    !existingHead ||
    existingHead.epoch !== page.epoch ||
    existingHead.generation !== page.generation
  ) {
    return page;
  }
  return {
    ...page,
    cursor: Math.max(existingHead.cursor, page.cursor),
    entries: withoutSupersededSyntheticEntry(
      mergeTranscriptEntries(existingHead.entries, page.entries)
    ),
    max_sequence: Math.max(existingHead.max_sequence, page.max_sequence),
  };
}

export function reconcileTranscriptTail<M extends TranscriptMessageLike>(
  data: TranscriptPages<M> | undefined,
  tail: TranscriptPage<M>
): TranscriptPages<M> {
  const existingHead = data?.pages[0];
  if (
    !data ||
    !existingHead ||
    existingHead.epoch !== tail.epoch ||
    existingHead.generation !== tail.generation
  ) {
    return withBoundedTranscriptHead(undefined, tail);
  }
  return withBoundedTranscriptHead(data, {
    ...tail,
    cursor: Math.max(existingHead.cursor, tail.cursor),
    entries: mergeTranscriptEntries(existingHead.entries, tail.entries),
  });
}

/**
 * Adds a message that only the client holds, such as the notice of a stop, after the loaded
 * history. The synthetic entry stays last until the daemon writes a later entry. A stop can arrive
 * without a sequence, so the entry counts from the latest sequence that the head holds.
 */
export function appendSyntheticTranscriptMessage<M extends TranscriptMessageLike>(
  data: TranscriptPages<M> | undefined,
  message: M,
  sequence: number
): TranscriptPages<M> | undefined {
  const head = data?.pages[0];
  if (!data || !head) return data;
  let latest = Math.max(sequence, head.cursor, head.max_sequence);
  // An admitted prompt is in the entries before the cursor reaches it.
  for (const entry of head.entries) {
    if (entry.sequence > latest) latest = entry.sequence;
  }
  const syntheticEntry: TranscriptEntry<M> = {
    message,
    sequence: latest,
    start_sequence: SYNTHETIC_ENTRY_START,
  };
  return withBoundedTranscriptHead(data, {
    ...head,
    entries: mergeTranscriptEntries(head.entries, [syntheticEntry]),
  });
}

/**
 * A synthetic entry states how the loaded history ended. A later daemon entry continues the
 * session, or is the durable record of the same stop. In both cases the synthetic entry leaves.
 */
function withoutSupersededSyntheticEntry<M extends TranscriptMessageLike>(
  entries: TranscriptEntry<M>[]
): TranscriptEntry<M>[] {
  const last = entries.at(-1);
  if (last?.start_sequence !== SYNTHETIC_ENTRY_START) return entries;
  return entries.some(entry => entry.sequence > last.sequence) ? entries.slice(0, -1) : entries;
}

function withBoundedTranscriptHead<M extends TranscriptMessageLike>(
  data: TranscriptPages<M> | undefined,
  merged: TranscriptPage<M>
): TranscriptPages<M> {
  const current = withoutSupersededSyntheticEntry(merged.entries);
  const head = current === merged.entries ? merged : { ...merged, entries: current };
  const headLimit = Math.max(1, head.limit);
  const headSplit = Math.max(0, head.entries.length - headLimit);
  // Within the limit (the common live delta) the head keeps its entries array.
  let overflow = headSplit === 0 ? [] : head.entries.slice(0, headSplit);
  const boundedHead = headSplit === 0 ? head : { ...head, entries: head.entries.slice(headSplit) };
  const existingHistory = data?.pages.slice(1) ?? [];
  const history: TranscriptPage<M>[] = [];

  for (const page of existingHistory) {
    if (overflow.length === 0) {
      history.push(page);
      continue;
    }
    const entries = mergeTranscriptEntries(overflow, page.entries);
    const pageLimit = Math.max(1, page.limit);
    const split = Math.max(0, entries.length - pageLimit);
    overflow = entries.slice(0, split);
    history.push({ ...page, entries: entries.slice(split) });
  }

  while (overflow.length > 0) {
    const template = history.at(-1) ?? boundedHead;
    const pageLimit = Math.max(1, template.limit);
    const split = Math.max(0, overflow.length - pageLimit);
    const entries = overflow.slice(split);
    overflow = overflow.slice(0, split);
    history.push({ ...template, entries });
  }

  const pageParams = data?.pageParams.slice(0, history.length + 1) ?? [undefined];
  while (pageParams.length < history.length + 1) pageParams.push(undefined);
  return { pages: [boundedHead, ...history], pageParams };
}
