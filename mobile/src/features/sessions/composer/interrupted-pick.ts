import { Platform } from "react-native";

import type { KeyValueStore } from "@/data/key-value-store";
import type { SessionRef } from "@/data/sessions";

type TextStore = Pick<KeyValueStore, "getString" | "set" | "remove">;

const KEY = "composer.picker";

/** The session whose picker was open when the earlier launch ended. */
const interrupted = new WeakMap<TextStore, string>();

const nameOf = ({ computerId, sessionId }: SessionRef) => `${computerId}.${sessionId}`;

/**
 * Runs the camera or the photo picker for a session. Android can end the app behind them, and then
 * the mark of the session stays in the encrypted store.
 */
export async function withPickMark<Result>(
  store: TextStore,
  session: SessionRef,
  pick: () => Promise<Result>
): Promise<Result> {
  if (Platform.OS !== "android") return pick();
  store.set(KEY, nameOf(session));
  try {
    return await pick();
  } finally {
    store.remove(KEY);
  }
}

/**
 * Reads the mark of the earlier launch. Call it once, when the encrypted store opens. True when a
 * photo can still wait for its session, so its file must stay until the next launch.
 */
export function findInterruptedPick(store: TextStore): boolean {
  const name = store.getString(KEY);
  if (!name) return false;
  store.remove(KEY);
  interrupted.set(store, name);
  return true;
}

/** True once, for the session that opened the picker. */
export function takeInterruptedPick(store: TextStore, session: SessionRef): boolean {
  if (interrupted.get(store) !== nameOf(session)) return false;
  interrupted.delete(store);
  return true;
}
