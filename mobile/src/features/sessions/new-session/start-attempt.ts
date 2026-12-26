import type { KeyValueStore } from "@/data/key-value-store";
import type { SessionRef } from "@/data/sessions";

import { createDraftStorage } from "../composer/draft-storage";

interface StartAttempt {
  /** The computer, the project, and the agent. */
  choice: string;
  key: string;
  startedAt: number;
  /** Older apps kept the created session until the first message succeeded. */
  ref?: SessionRef | null;
  restoreDraft?: boolean;
}

type AttemptStore = Pick<KeyValueStore, "getString" | "set" | "remove">;

const KEY = "new-session.attempt";
const OLD_DRAFT = "new-session.draft";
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
  const read = (): StartAttempt[] => {
    try {
      const saved: unknown = JSON.parse(store.getString(KEY) ?? "null");
      // Earlier versions saved one attempt with a prompt. Never replay that prompt.
      if (Array.isArray(saved)) return saved.filter(isRecent);
      if (!isRecent(saved)) return [];
      const { choice, key, startedAt, ref } = saved;
      return [{ choice, key, startedAt, ref, restoreDraft: true }];
    } catch {
      return [];
    }
  };
  return {
    find: (choice: string) => read().find(attempt => attempt.choice === choice),
    save(attempt: StartAttempt) {
      const attempts = read();
      const others = attempts.filter(item => item.choice !== attempt.choice);
      // Only the old sheet wrote a global draft. Keep its destination through a retry.
      const restoreDraft = store.getString(OLD_DRAFT) && !others.some(item => item.restoreDraft);
      store.set(
        KEY,
        JSON.stringify([...others, restoreDraft ? { ...attempt, restoreDraft: true } : attempt])
      );
    },
    finish(key: string, ref: SessionRef) {
      const attempts = read();
      const finished = attempts.find(item => item.key === key);
      if (!finished) return;
      const remaining = attempts.filter(item => item.key !== key);
      const text = finished.restoreDraft && store.getString(OLD_DRAFT);
      if (text) {
        const draft = createDraftStorage(store, ref);
        const existing = draft.read();
        if (existing !== text) draft.write(existing ? `${existing}\n\n${text}` : text);
        store.remove(OLD_DRAFT);
      }
      if (remaining.length) store.set(KEY, JSON.stringify(remaining));
      else store.remove(KEY);
    },
  };
}

export type AttemptStorage = ReturnType<typeof createAttemptStorage>;
