import type { SessionRef } from "@/data/sessions";

import type { SessionStore } from "../session-store";

const open = new Map<string, SessionStore>();

const keyOf = ({ computerId, sessionId }: SessionRef) => `${computerId}:${sessionId}`;

/** Shares the live session of an open screen with its details sheet, which is another route. */
export function shareOpenSession(ref: SessionRef, store: SessionStore): () => void {
  const key = keyOf(ref);
  open.set(key, store);
  return () => {
    if (open.get(key) === store) open.delete(key);
  };
}

export function openSessionStore(ref: SessionRef): SessionStore | null {
  return open.get(keyOf(ref)) ?? null;
}
