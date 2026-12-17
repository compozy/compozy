import { createStore } from "@xstate/store";

import {
  isRemoteComputerId,
  LOCAL_COMPUTER_ID,
  normalizeComputerId,
  type ComputerId,
} from "@/lib/computer-scope";

import type { SessionListTarget, SessionPayload } from "../types";

/** Stable identity of one session row across computers (`P6`). */
export interface SessionRowRef {
  computerId: ComputerId;
  sessionId: string;
}

const SESSION_ROW_KEY_SEP = "\u0000";
const OCCURRENCE_SEP = "\u0001";
const section = Symbol("sessionLabelSection");
type SessionRow = Pick<SessionListTarget, "id" | "computerId"> & { [section]?: string };

// Each page can publish the same rows on every render. Keep the displayed copies stable
// until their source row changes, so selection updates cannot trigger another publication.
const occurrences = new WeakMap<object, Map<string, object>>();

/** Keep the section on display copies only. It is never part of a session request. */
export function withSessionOccurrence<T extends { id: string }>(session: T, sectionKey: string): T {
  let copies = occurrences.get(session);
  if (!copies) {
    copies = new Map();
    occurrences.set(session, copies);
  }
  const cached = copies.get(sectionKey);
  if (cached) return cached as T;
  const copy = { ...session, [section]: sectionKey };
  copies.set(sectionKey, copy);
  return copy;
}

/** Bulk actions use the canonical session even if the operator selected several occurrences. */
export function distinctSessionTargets(rows: readonly SessionPayload[]): SessionPayload[] {
  const targets = new Map<string, SessionPayload>();
  for (const row of rows) {
    const key = sessionOwnerKeyFor(row);
    if (!targets.has(key)) targets.set(key, withoutSessionOccurrence(row));
  }
  return [...targets.values()];
}

/** Lifecycle actions address the session tree by computer and session, independent of its section. */
export function withoutSessionOccurrence<T extends SessionRow>(session: T): T {
  if (session[section] === undefined) return session;
  const owner = { ...session };
  delete owner[section];
  return owner;
}

/**
 * Canonical key for one row in maps, React keys, selection sets and drag payloads.
 * Local rows keep their bare session id; remote rows prefix their computer id so
 * identical session ids on two daemons never collide. An omitted computer is local.
 */
export function sessionRowKey(ref: { computerId?: ComputerId; sessionId: string }): string {
  const computerId = normalizeComputerId(ref.computerId);
  return isRemoteComputerId(computerId)
    ? `${computerId}${SESSION_ROW_KEY_SEP}${ref.sessionId}`
    : ref.sessionId;
}

/** Recovers `{ computerId, sessionId }` from a key produced by `sessionRowKey`. */
export function parseSessionRowKey(rowKey: string): SessionRowRef {
  const end = rowKey.indexOf(OCCURRENCE_SEP);
  const key = end < 0 ? rowKey : rowKey.slice(0, end);
  const separator = key.indexOf(SESSION_ROW_KEY_SEP);
  if (separator === -1) return { computerId: LOCAL_COMPUTER_ID, sessionId: key };
  return {
    computerId: normalizeComputerId(key.slice(0, separator)),
    sessionId: key.slice(separator + 1),
  };
}

/** Each occurrence is selectable. Actions still address the same session on its computer. */
export function sessionRowKeyFor(session: SessionRow, computerId?: ComputerId): string {
  const owner = sessionOwnerKeyFor(session, computerId);
  return sessionOccurrenceKey(owner, session[section]);
}

export function sessionSectionKey(session: SessionRow): string | undefined {
  return session[section];
}

export function sessionOccurrenceKey(owner: string, bucket?: string | null): string {
  return bucket == null ? owner : owner + OCCURRENCE_SEP + bucket;
}

export function sessionOwnerKeyFor(session: SessionRow, computerId?: ComputerId): string {
  return sessionRowKey({
    computerId: computerId ?? sessionComputerOf(session),
    sessionId: session.id,
  });
}

/** Stamps computer ownership onto a fetched session payload so structural sharing preserves it. */
export function withSessionComputer<T extends SessionPayload>(
  session: T,
  computerId?: ComputerId
): T {
  const normalized = normalizeComputerId(computerId);
  if (!isRemoteComputerId(normalized)) return session;
  return session.computerId === normalized ? session : { ...session, computerId: normalized };
}

/** Stamps computer ownership onto a page of fetched session payloads. */
export function withSessionsComputer<T extends SessionPayload>(
  sessions: readonly T[],
  computerId?: ComputerId
): T[] {
  const normalized = normalizeComputerId(computerId);
  if (!isRemoteComputerId(normalized)) return [...sessions];
  return sessions.map(session => withSessionComputer(session, normalized));
}

/** Resolves the computer owning a session payload; defaults to this computer. */
export function sessionComputerOf(
  session: Pick<SessionListTarget, "computerId">,
  fallback?: ComputerId
): ComputerId {
  return normalizeComputerId(session.computerId ?? fallback);
}

interface SessionDragComputerContext {
  sourceComputerId: ComputerId | null;
  refusedComputerId: ComputerId | null;
}

/**
 * Shared drag-source computer state across sibling computer sections.
 * HTML5 dragover cannot read `dataTransfer` values, so a section checks this store
 * to refuse a drop from another computer and show the Q10 refusal reason inline.
 */
export const sessionDragComputerStore = createStore({
  context: {
    sourceComputerId: null,
    refusedComputerId: null,
  } as SessionDragComputerContext,
  on: {
    started: (_context, { computerId }: { computerId: ComputerId }) => ({
      sourceComputerId: normalizeComputerId(computerId),
      refusedComputerId: null,
    }),
    hoveredComputer: (context, { computerId }: { computerId: ComputerId }) => {
      if (context.sourceComputerId === null) return context;
      const target = normalizeComputerId(computerId);
      const refusedComputerId = target !== context.sourceComputerId ? target : null;
      return context.refusedComputerId === refusedComputerId
        ? context
        : { ...context, refusedComputerId };
    },
    leftComputer: (context, { computerId }: { computerId: ComputerId }) => {
      const target = normalizeComputerId(computerId);
      return context.refusedComputerId === target
        ? { ...context, refusedComputerId: null }
        : context;
    },
    ended: () => ({
      sourceComputerId: null,
      refusedComputerId: null,
    }),
  },
});
