import type { KeyValueStore } from "@/data/key-value-store";
import type { SessionRef } from "@/data/sessions";

import type { DraftStorage } from "./composer-store";

/** The draft of one session in the encrypted store. Sign-out deletes it with that store. */
export function createDraftStorage(
  store: Pick<KeyValueStore, "getString" | "set" | "remove">,
  { computerId, sessionId }: SessionRef
): DraftStorage {
  const key = `composer.draft.${computerId}.${sessionId}`;
  return {
    read: () => store.getString(key) ?? "",
    write: text => (text ? store.set(key, text) : store.remove(key)),
  };
}
