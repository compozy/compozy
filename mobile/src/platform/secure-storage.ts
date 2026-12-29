// Encrypted MMKV instance for the few things the app keeps on disk (Business Rule 35): the
// session-list snapshot per computer, notification preferences, app-lock timestamps, message drafts,
// the session of an open photo picker, new session choices, and list settings, filters, and folds.
// The encryption key comes from the Keychain / Keystore through compozy-bridge.
import { createMMKV, deleteMMKV, type MMKV } from "react-native-mmkv";

import { CompozyBridge } from "compozy-bridge";

import type { KeyValueStore } from "@/data/key-value-store";

const INSTANCE_ID = "compozy-secure";

let instance: MMKV | null = null;

/**
 * Opens the encrypted store with the current key. After a sign-out the key is new: the open store
 * takes it and keeps its values. The key it already has changes nothing.
 */
export async function openSecureStorage(): Promise<KeyValueStore> {
  const encryptionKey = await CompozyBridge.storageKey();
  if (instance) instance.encrypt(encryptionKey, "AES-256");
  else instance = createMMKV({ id: INSTANCE_ID, encryptionKey, encryptionType: "AES-256" });
  return instance;
}

/**
 * Deletes every value. Runs on sign-out, on remote revocation, and at a start without an account.
 * Returns the empty store, or null when it did not open yet.
 *
 * `deleteMMKV` frees the native store, but `react-native-mmkv` still calls it each time the app
 * becomes active, until the garbage collector takes the object. So a store that opened stays open
 * for the life of the app, and only a store that never opened loses its file.
 */
export function deleteSecureStorage(): KeyValueStore | null {
  if (instance) instance.clearAll();
  else deleteMMKV(INSTANCE_ID);
  return instance;
}
