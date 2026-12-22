// Encrypted MMKV instance for the few things the app keeps on disk (Business Rule 35): the
// session-list snapshot per computer, notification preferences, app-lock timestamps, message drafts,
// and the last choices of a new session.
// The encryption key comes from the Keychain / Keystore through compozy-bridge.
import { createMMKV, deleteMMKV, type MMKV } from "react-native-mmkv";

import { CompozyBridge } from "compozy-bridge";

import type { KeyValueStore } from "@/data/key-value-store";

const INSTANCE_ID = "compozy-secure";

let instance: MMKV | null = null;

/** Opens the encrypted store. Call once at startup before any read. */
export async function openSecureStorage(): Promise<KeyValueStore> {
  if (instance) return instance;
  const encryptionKey = await CompozyBridge.storageKey();
  instance = createMMKV({ id: INSTANCE_ID, encryptionKey, encryptionType: "AES-256" });
  return instance;
}

/** Deletes every value and the instance file. Runs on sign-out and remote revocation. */
export function deleteSecureStorage(): void {
  instance?.clearAll();
  instance = null;
  deleteMMKV(INSTANCE_ID);
}
