import type { PromptSend } from "@compozy/client-core";

import type { KeyValueStore } from "@/data/key-value-store";
import type { SessionRef } from "@/data/sessions";

import type { ComposerStore } from "../composer/composer-store";
import { createDraftStorage } from "../composer/draft-storage";

interface StartAttempt {
  /** The computer, the project, and the agent. */
  choice: string;
  key: string;
  startedAt: number;
  /** Older apps kept the created session until the first message succeeded. */
  ref?: SessionRef | null;
}

interface LegacyStart extends StartAttempt {
  send?: PromptSend;
}

type AttemptStore = Pick<KeyValueStore, "getString" | "set" | "remove">;

const KEY = "new-session.attempts";
const OLD_START = "new-session.attempt";
const OLD_DRAFT = "new-session.draft";
/** The computer remembers a creation key for ten minutes. */
const LIFETIME_MS = 10 * 60_000;

function read(store: AttemptStore, key: string): unknown {
  try {
    return JSON.parse(store.getString(key) ?? "null");
  } catch {
    return null;
  }
}

function isAttempt(value: unknown): value is StartAttempt {
  if (!value || typeof value !== "object") return false;
  const { choice, key, startedAt } = value as Partial<StartAttempt>;
  return (
    typeof choice === "string" &&
    typeof key === "string" &&
    key.length > 0 &&
    typeof startedAt === "number"
  );
}

function legacyStart(store: AttemptStore): LegacyStart | null {
  const saved = read(store, OLD_START);
  return isAttempt(saved) ? saved : null;
}

const retryKey = (ref: SessionRef) =>
  `new-session.retry.${JSON.stringify([ref.computerId, ref.workspaceId, ref.sessionId])}`;

/** A previous version could lose the reply after the computer accepted its prompt. */
export function pendingStartPrompt(store: AttemptStore, ref: SessionRef) {
  const key = retryKey(ref);
  const send = read(store, key) as PromptSend | null;
  if (!send?.messageId || !send.idempotencyKey || typeof send.text !== "string") return null;
  return { send, clear: () => store.remove(key) };
}

function recoverDraft(store: AttemptStore, saved: LegacyStart, ref: SessionRef) {
  const text = store.getString(OLD_DRAFT);
  const { send } = saved;
  // The user could edit the global draft or change projects after the failed start.
  if (!text || !send || text.trim() !== send.text) return;
  if (saved.ref) {
    // Only the outbox can reconcile this message with the transcript and retry the same send.
    if (!send.messageId || !send.idempotencyKey) return;
    store.set(retryKey(ref), JSON.stringify(send));
  } else {
    // Without a session reference the old app had not yet attempted delivery.
    const draft = createDraftStorage(store, ref);
    if (draft.read()) return;
    draft.write(text);
  }
  store.remove(OLD_DRAFT);
}

/** Only the user can choose a destination for text that has no active start. */
export function previousDraftAction(
  store: AttemptStore,
  composer: Pick<ComposerStore, "getSnapshot" | "restore">
) {
  const { text, quote, images, editing } = composer.getSnapshot();
  if (text || quote || images.length || editing) return undefined;
  const previous = store.getString(OLD_DRAFT);
  if (!previous?.trim()) return undefined;
  const owner = legacyStart(store);
  if (owner?.send?.text === previous.trim() && (owner.ref || recent(owner))) return undefined;
  return () => {
    if (store.getString(OLD_DRAFT) !== previous) return;
    if (composer.restore({ text: previous, attachments: [], imageUris: [] })) {
      store.remove(OLD_DRAFT);
    }
  };
}

function recent({ startedAt }: StartAttempt): boolean {
  return Date.now() - startedAt < LIFETIME_MS;
}

/** Keep unresolved starts separate when the user changes projects between retries. */
export function createAttemptStorage(store: AttemptStore) {
  const attempts = (): StartAttempt[] => {
    const saved = read(store, KEY);
    return Array.isArray(saved) ? saved.filter(isAttempt).filter(recent) : [];
  };
  return {
    find(choice: string) {
      const old = legacyStart(store);
      if (old?.choice === choice && (old.ref || recent(old))) return old;
      return attempts().find(item => item.choice === choice);
    },
    save({ choice, key, startedAt }: StartAttempt) {
      const others = attempts().filter(item => item.choice !== choice);
      store.set(KEY, JSON.stringify([...others, { choice, key, startedAt }]));
      const old = legacyStart(store);
      if (old?.choice === choice && old.key !== key) store.remove(OLD_START);
    },
    finish(key: string, ref: SessionRef) {
      const old = legacyStart(store);
      if (old?.key === key) {
        recoverDraft(store, old, ref);
        store.remove(OLD_START);
      }
      const remaining = attempts().filter(item => item.key !== key);
      if (remaining.length) store.set(KEY, JSON.stringify(remaining));
      else store.remove(KEY);
    },
  };
}

export type AttemptStorage = ReturnType<typeof createAttemptStorage>;
