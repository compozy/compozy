import * as Application from "expo-application";
import { Platform } from "react-native";

import type { KeyValueStore } from "@/data/key-value-store";

const KEY_LAST_ERROR = "diagnostics.last_error";
const MAX_MESSAGE = 200;
const MAX_FRAMES = 20;

/**
 * The engine writes these messages, and they name code: "Cannot read property 'map' of undefined".
 * Every other message can quote the text that failed, and that text can come from a session.
 */
const CODE_ERRORS: ReadonlySet<string> = new Set(["TypeError", "ReferenceError", "RangeError"]);

interface LastError {
  at: string;
  version: string;
  /** The part of the app that failed, such as "screen". */
  part: string;
  error: string;
  frames: string[];
}

function appVersion(): string {
  const { nativeApplicationVersion, nativeBuildVersion } = Application;
  return `${nativeApplicationVersion ?? "unknown"} (${nativeBuildVersion ?? "unknown"})`;
}

function describe(error: unknown): Pick<LastError, "error" | "frames"> {
  if (!(error instanceof Error)) return { error: "Unknown error", frames: [] };
  const { name, message, stack = "" } = error;
  return {
    error: CODE_ERRORS.has(name) ? `${name}: ${message.slice(0, MAX_MESSAGE)}` : name,
    // The stack starts with the message.
    frames: stack
      .replace(message, "")
      .split("\n")
      .map(line => line.trim())
      .filter(line => line.startsWith("at "))
      .slice(0, MAX_FRAMES),
  };
}

function readLastError(store: Pick<KeyValueStore, "getString">): LastError | null {
  try {
    return JSON.parse(store.getString(KEY_LAST_ERROR) ?? "null") as LastError | null;
  } catch {
    // An unreadable record is the same as no record. The next error replaces it.
    return null;
  }
}

/**
 * Keeps the last error of the interface on this phone, in the encrypted store. No crash service gets
 * it (Privacy constraint of the app spec), and it holds no session text. Sign-out deletes it.
 */
export function recordError(store: Pick<KeyValueStore, "set">, part: string, error: unknown): void {
  const last: LastError = {
    at: new Date().toISOString(),
    version: appVersion(),
    part,
    ...describe(error),
  };
  try {
    store.set(KEY_LAST_ERROR, JSON.stringify(last));
  } catch {
    // A full phone refuses the write. A second error must not replace the message on the screen.
  }
}

/** The text that the user can send to support. It is in English in every language of the app. */
export function diagnosticsText(store: Pick<KeyValueStore, "getString">): string {
  const last = readLastError(store);
  const app = [`CompozyOS ${appVersion()}`, `${Platform.OS} ${Platform.Version}`];
  if (!last) return [...app, "Last error: none"].join("\n");
  return [
    ...app,
    `Last error: ${last.at}, version ${last.version}`,
    `Part: ${last.part}`,
    last.error,
    ...last.frames,
  ].join("\n");
}
