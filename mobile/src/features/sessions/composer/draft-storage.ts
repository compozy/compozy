import type { KeyValueStore } from "@/data/key-value-store";
import type { SessionRef } from "@/data/sessions";

import type { DraftStorage } from "./composer-store";

type TextStore = Pick<KeyValueStore, "getString" | "set" | "remove">;

const storageAt = (store: TextStore, key: string): DraftStorage => ({
  read: () => store.getString(key) ?? "",
  write: text => (text ? store.set(key, text) : store.remove(key)),
});

/**
 * Typed text of one session in the encrypted store: the draft in the field, or the prompts that the
 * computer did not accept yet. Sign-out deletes it with that store.
 */
export function createDraftStorage(
  store: TextStore,
  { computerId, sessionId }: SessionRef,
  kind: "draft" | "unsent" = "draft"
): DraftStorage {
  return storageAt(store, `composer.${kind}.${computerId}.${sessionId}`);
}

/** The prompt of a session that did not start yet, for every computer. */
export function createNewSessionDraft(store: TextStore): DraftStorage {
  return storageAt(store, "new-session.draft");
}
