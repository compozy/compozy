import type { KeyValueStore } from "@/data/key-value-store";
import type { SessionRef } from "@/data/sessions";

import { createDraftStorage } from "../composer/draft-storage";

interface StartAttempt {
  /** The computer, the project, and the agent. */
  choice: string;
  key: string;
  startedAt: number;
}

type AttemptStore = Pick<KeyValueStore, "getString" | "set" | "remove">;

const KEY = "new-session.attempts";
/** The computer remembers a creation key for ten minutes. */
const LIFETIME_MS = 10 * 60_000;

function isRecent(value: unknown): value is StartAttempt {
  if (!value || typeof value !== "object") return false;
  const { choice, key, startedAt } = value as Partial<StartAttempt>;
  return (
    typeof choice === "string" &&
    typeof key === "string" &&
    key.length > 0 &&
    typeof startedAt === "number" &&
    Date.now() - startedAt < LIFETIME_MS
  );
}

/** Keep unresolved starts separate when the user changes projects between retries. */
export function createAttemptStorage(store: AttemptStore) {
  const attempts = (): StartAttempt[] => {
    try {
      const saved: unknown = JSON.parse(store.getString(KEY) ?? "null");
      return Array.isArray(saved) ? saved.filter(isRecent) : [];
    } catch {
      return [];
    }
  };
  return {
    find: (choice: string) => attempts().find(item => item.choice === choice),
    save(attempt: StartAttempt) {
      const others = attempts().filter(item => item.choice !== attempt.choice);
      store.set(KEY, JSON.stringify([...others, attempt]));
    },
    finish(key: string, ref: SessionRef) {
      // Test builds kept one draft on the sheet. Move only its text and never replay a send.
      const text = store.getString("new-session.draft");
      if (text) {
        // After a lost reply, the user may have opened the session from the list and typed there.
        const draft = createDraftStorage(store, ref);
        const existing = draft.read();
        if (existing !== text) draft.write(existing ? `${existing}\n\n${text}` : text);
      }
      store.remove("new-session.draft");
      store.remove("new-session.attempt");

      const remaining = attempts().filter(item => item.key !== key);
      if (remaining.length) store.set(KEY, JSON.stringify(remaining));
      else store.remove(KEY);
    },
  };
}

export type AttemptStorage = ReturnType<typeof createAttemptStorage>;
