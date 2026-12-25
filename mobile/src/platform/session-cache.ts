import type { SessionCacheStore } from "@/data/computer-sessions";
import type { KeyValueStore } from "@/data/key-value-store";
import type { CachedSessionList } from "@/data/sessions";

/** The number changes with the shape of the rows. The next list replaces a copy that is not read. */
const KEY_SESSION_LISTS = "sessions.lists.3";

/** Keeps the last session list of each computer in the encrypted store (Business Rule 35). */
export function createSessionCache(
  store: Pick<KeyValueStore, "getString" | "set">
): SessionCacheStore {
  return {
    async read() {
      try {
        const lists: unknown = JSON.parse(store.getString(KEY_SESSION_LISTS) ?? "[]");
        return Array.isArray(lists) ? (lists as CachedSessionList[]) : [];
      } catch {
        // An unreadable copy is the same as no copy. The next list replaces it.
        return [];
      }
    },
    async write(lists) {
      store.set(KEY_SESSION_LISTS, JSON.stringify(lists));
    },
  };
}
