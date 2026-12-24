import type { OsPaletteSessionResult } from "../hooks/use-os-palette-entities";

/** The identity of a session row. A session can have one row in each group. */
export function paletteSessionRowValue(
  session: Pick<OsPaletteSessionResult, "sessionId" | "find">
): string {
  return `${session.find ? "message" : "session"}:${session.sessionId}`;
}
