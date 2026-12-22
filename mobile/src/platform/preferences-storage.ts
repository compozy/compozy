import { createMMKV } from "react-native-mmkv";

import type { KeyValueStore } from "@/data/key-value-store";

/**
 * Choices of this phone that stay after a sign-out. The store opens without a key, so the app can
 * read the theme before its first render. It holds no account or session data.
 */
export function openPreferences(): KeyValueStore {
  return createMMKV({ id: "compozy-preferences" });
}
