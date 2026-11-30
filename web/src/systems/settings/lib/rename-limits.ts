/** Longest display name the shared rename dialog accepts, in UTF-8 bytes, matching the Cloud name limit. */
export const SETTINGS_RENAME_MAX_BYTES = 128;

const encoder = new TextEncoder();

/** Counts a name the way CompozyOS Cloud does: UTF-8 bytes, not characters. */
export function renameByteLength(name: string): number {
  return encoder.encode(name).length;
}
