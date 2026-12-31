import { createStoreLogic } from "@xstate/store";

import type { ComputerId } from "@/lib/computer-scope";

import { isSubagentSession } from "../lib/session-hierarchy";
import { sessionIsInLater } from "../lib/session-later";
import { sessionOwnerKeyFor } from "../lib/session-row-ref";
import type { SessionListTarget, SessionPayload } from "../types";

/** A change that takes a row out of the list or board that shows it. */
export type SessionDepartureKind = "archive" | "unarchive" | "later" | "back-from-later" | "delete";

/** One object for each request, so that a request releases only its own rows. */
interface SessionDeparture {
  readonly kind: SessionDepartureKind;
}

/** The rows on their way out, by owner key. */
export type SessionDepartures = ReadonlyMap<string, SessionDeparture>;

type SessionDeparturesEvents = {
  left: { keys: readonly string[]; departure: SessionDeparture };
  /** Without a departure, the rows come back whatever request holds them. */
  released: { keys: readonly string[]; departure?: SessionDeparture };
};

const sessionDeparturesLogic = createStoreLogic<
  { rows: SessionDepartures },
  SessionDeparturesEvents
>({
  context: { rows: new Map() },
  on: {
    left: ({ rows }, { keys, departure }) => {
      const next = new Map(rows);
      for (const key of keys) next.set(key, departure);
      return { rows: next };
    },
    released: ({ rows }, { keys, departure }) => {
      const next = new Map(rows);
      for (const key of keys) {
        if (departure === undefined || next.get(key) === departure) next.delete(key);
      }
      return next.size === rows.size ? undefined : { rows: next };
    },
  },
});

/**
 * The sessions that leave a list or a board while the daemon answers. Only the views read it: the
 * catalog cache and the windows keep the daemon's answer, because the window that asked for the
 * change must stay mounted until the request settles (#1384).
 */
export const sessionDeparturesStore = sessionDeparturesLogic.createStore();

/** Takes the rows out of the views at once. The answer puts back what the request still holds. */
export function startSessionDeparture(
  kind: SessionDepartureKind,
  sessions: readonly Pick<SessionListTarget, "id" | "computerId">[],
  computerId?: ComputerId
): () => void {
  const departure: SessionDeparture = { kind };
  const keys = sessions.map(session => sessionOwnerKeyFor(session, computerId));
  sessionDeparturesStore.trigger.left({ keys, departure });
  return () => sessionDeparturesStore.trigger.released({ keys, departure });
}

/** Puts the rows back in the views before their request releases them, for an Undo. */
export function returnDepartedSessions(
  sessions: readonly Pick<SessionListTarget, "id" | "computerId">[]
): void {
  sessionDeparturesStore.trigger.released({
    keys: sessions.map(session => sessionOwnerKeyFor(session)),
  });
}

/** Only a row that still shows the state before the change leaves. A reread row stays. */
export function sessionIsLeaving(rows: SessionDepartures, session: SessionPayload): boolean {
  if (rows.size === 0) return false;
  switch (rows.get(sessionOwnerKeyFor(session))?.kind) {
    case "archive":
      return !session.archived_at;
    case "unarchive":
      return Boolean(session.archived_at);
    case "later":
      return !sessionIsInLater(session);
    case "back-from-later":
      return sessionIsInLater(session);
    case "delete":
      return true;
    default:
      return false;
  }
}

/**
 * The row as its departure leaves it, or `null` after a delete. A row that does not leave stays the
 * same object. `confirmed` is the daemon's answer when the request changed one session.
 */
export function departedSession(
  rows: SessionDepartures,
  session: SessionPayload,
  confirmed?: SessionPayload
): SessionPayload | null {
  if (!sessionIsLeaving(rows, session)) return session;
  const answer = confirmed?.id === session.id ? confirmed : undefined;
  const now = new Date().toISOString();
  switch (rows.get(sessionOwnerKeyFor(session))?.kind) {
    case "archive":
      // The archive also takes the session out of Later.
      return {
        ...session,
        archived_at: answer?.archived_at ?? now,
        later: undefined,
        returned_from_later_at: undefined,
      };
    case "unarchive":
      return { ...session, archived_at: null };
    case "later":
      return { ...session, later: answer?.later ?? { parked_at: now, pending_messages: 0 } };
    case "back-from-later":
      return { ...session, later: null };
    default:
      return null;
  }
}

/**
 * The child rows that a thread still shows, or `null` when the thread leaves as a whole. Later
 * takes the complete thread. An archive takes the subagents and the children it includes, so the
 * root stays while another child holds it. A delete takes only the sessions that it names.
 */
export function sessionThreadInView(
  rows: SessionDepartures,
  root: SessionPayload,
  childSessions: readonly SessionPayload[]
): readonly SessionPayload[] | null {
  if (rows.size === 0) return childSessions;
  const rootLeaves = sessionIsLeaving(rows, root);
  const kind = rows.get(sessionOwnerKeyFor(root))?.kind;
  const takesSubagents = rootLeaves && kind !== "delete";
  const staying = childSessions.filter(
    child => !sessionIsLeaving(rows, child) && !(takesSubagents && isSubagentSession(child))
  );
  if (rootLeaves) {
    if (kind === "later" || kind === "back-from-later" || staying.length === 0) return null;
  }
  return staying.length === childSessions.length ? childSessions : staying;
}
