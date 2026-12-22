import type { KeyValueStore } from "@/data/key-value-store";
import type { SessionRef } from "@/data/sessions";

import type { DraftStorage } from "./composer-store";

/**
 * Typed text of one session in the encrypted store: the draft in the field, or the prompts that the
 * computer did not accept yet. Sign-out deletes it with that store.
 */
export function createDraftStorage(
  store: Pick<KeyValueStore, "getString" | "set" | "remove">,
  { computerId, sessionId }: SessionRef,
  kind: "draft" | "unsent" = "draft"
): DraftStorage {
  const key = `composer.${kind}.${computerId}.${sessionId}`;
  return {
    read: () => store.getString(key) ?? "",
    write: text => (text ? store.set(key, text) : store.remove(key)),
  };
}
