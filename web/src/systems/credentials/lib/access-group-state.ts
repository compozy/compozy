/** `failed` has no rows to show. A failed reread keeps the last ones. */
export type AccessGroupState = "loading" | "failed" | "empty" | "ready";

/** A read that has rows stays on the screen when a later one fails. */
export function accessGroupState(rows: number | undefined, failed: boolean): AccessGroupState {
  if (rows === undefined) return failed ? "failed" : "loading";
  return rows === 0 ? "empty" : "ready";
}
