import type { PromptSend } from "@compozy/client-core";

import type { KeyValueStore } from "@/data/key-value-store";
import type { SessionRef } from "@/data/sessions";

/** A start that did not end yet. It has all that a repeat needs to stay the same start. */
export interface StartAttempt {
  /** The computer, the project, and the agent. */
  choice: string;
  /** The computer creates one session for one key. */
  key: string;
  /** Null until the computer answers. */
  ref: SessionRef | null;
  send: PromptSend;
  startedAt: number;
}

type AttemptStore = Pick<KeyValueStore, "getString" | "set" | "remove">;

const KEY = "new-session.attempt";
/** A computer forgets the key of a new session after this time. */
const LIFETIME_MS = 10 * 60_000;

/**
 * The last start in the encrypted store. A sheet that opens again, or an app that starts again,
 * then repeats it and does not make a second session. Sign-out deletes it with that store.
 */
export function createAttemptStorage(store: AttemptStore) {
  const read = (): StartAttempt | null => {
    try {
      const saved = JSON.parse(store.getString(KEY) ?? "null") as StartAttempt | null;
      return saved && Date.now() - saved.startedAt < LIFETIME_MS ? saved : null;
    } catch {
      // An unreadable start is the same as no start. The next one replaces it.
      return null;
    }
  };
  return {
    /** The start with the same choice and the same text. */
    find(choice: string, text: string): StartAttempt | null {
      const saved = read();
      return saved?.choice === choice && saved.send?.text === text ? saved : null;
    },
    save: (attempt: StartAttempt) => store.set(KEY, JSON.stringify(attempt)),
    /** Removes this start. A newer one stays. */
    remove(key: string) {
      if (read()?.key === key) store.remove(KEY);
    },
  };
}

export type AttemptStorage = ReturnType<typeof createAttemptStorage>;
