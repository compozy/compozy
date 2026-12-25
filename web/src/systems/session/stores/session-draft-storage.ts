export const SESSION_DRAFTS_STORAGE_KEY = "compozy:session:drafts:v1";

interface SessionDraftStorageEnvelope {
  drafts: Record<string, string>;
  version: 1;
}

/**
 * Draft slots no surface reads any more. The empty-desktop prompt once shared
 * one slot across projects; it is now kept per project, so the shared slot is
 * dropped on load rather than guessed onto whichever project happens to open.
 */
const RETIRED_DRAFT_SLOTS: ReadonlySet<string> = new Set(["desktop:new-session"]);

function normalizedDrafts(value: object): Record<string, string> {
  return Object.fromEntries(
    Object.entries(value).filter(
      (entry): entry is [string, string] =>
        entry[0].length > 0 &&
        !RETIRED_DRAFT_SLOTS.has(entry[0]) &&
        typeof entry[1] === "string" &&
        entry[1].length > 0
    )
  );
}

/** The drafts of one stored value, or null when the value cannot be read as this version. */
function draftsFromStorageValue(value: string | null): Record<string, string> | null {
  if (!value) return {};

  try {
    const parsed: unknown = JSON.parse(value);
    if (typeof parsed !== "object" || parsed === null || Array.isArray(parsed)) return null;
    const envelope = parsed as Partial<SessionDraftStorageEnvelope>;
    const { drafts } = envelope;
    if (typeof drafts !== "object" || drafts === null || Array.isArray(drafts)) return null;
    return envelope.version === 1 ? normalizedDrafts(drafts) : null;
  } catch (error) {
    console.error("Failed to read persisted session drafts", error);
    return null;
  }
}

export const DRAFT_KEY_PREFIX = "compozy:session:draft:v2:";

function migrateDrafts(storage: Storage): Record<string, string> {
  const legacy = storage.getItem(SESSION_DRAFTS_STORAGE_KEY);
  if (legacy === null) return {};
  const drafts = draftsFromStorageValue(legacy);
  if (!drafts) return {};
  // Keep the original until all slots are durable. A second window or an
  // interrupted migration may already have written a newer slot.
  try {
    for (const [id, text] of Object.entries(drafts)) {
      const key = DRAFT_KEY_PREFIX + id;
      if (storage.getItem(key) === null && storage.getItem(SESSION_DRAFTS_STORAGE_KEY) === legacy) {
        storage.setItem(key, text);
      }
    }
    if (storage.getItem(SESSION_DRAFTS_STORAGE_KEY) === legacy) {
      storage.removeItem(SESSION_DRAFTS_STORAGE_KEY);
    }
    return {};
  } catch (error) {
    console.error("Failed to migrate session drafts", error);
    return drafts;
  }
}

export function readPersistedDrafts(): Record<string, string> | null {
  if (typeof window === "undefined") return {};
  try {
    const storage = window.localStorage;
    const drafts = migrateDrafts(storage);
    const entries: [string, string][] = [];
    for (let i = 0; i < storage.length; i++) {
      const key = storage.key(i);
      if (!key?.startsWith(DRAFT_KEY_PREFIX)) continue;
      const id = key.slice(DRAFT_KEY_PREFIX.length);
      const text = storage.getItem(key);
      if (id && text && !RETIRED_DRAFT_SLOTS.has(id)) entries.push([id, text]);
    }
    return { ...drafts, ...Object.fromEntries(entries) };
  } catch (error) {
    console.error("Failed to access persisted session drafts", error);
    return null;
  }
}

export function writePersistedDraft(id: string, text: string | undefined): boolean {
  if (typeof window === "undefined") return true;
  try {
    const storage = window.localStorage;
    const key = DRAFT_KEY_PREFIX + id;
    if (text) {
      storage.setItem(key, text);
    } else {
      // A full storage area can interrupt migration. Preserve all other
      // legacy entries, but do not let a sent draft return on reload.
      const legacy = storage.getItem(SESSION_DRAFTS_STORAGE_KEY);
      if (legacy !== null) {
        const drafts = draftsFromStorageValue(legacy);
        if (drafts && Object.hasOwn(drafts, id)) {
          delete drafts[id];
          storage.setItem(SESSION_DRAFTS_STORAGE_KEY, JSON.stringify({ drafts, version: 1 }));
        }
      }
      storage.removeItem(key);
    }
    return true;
  } catch (error) {
    console.error("Failed to persist a session draft", error);
    return false;
  }
}
