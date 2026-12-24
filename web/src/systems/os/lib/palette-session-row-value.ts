import type { OsPaletteSessionResult } from "../hooks/use-os-palette-entities";

type PaletteSessionRow = Pick<OsPaletteSessionResult, "sessionId" | "find" | "view">;

/** What found the session: its title, a sentence, or a file or a command that it used. */
export function paletteSessionRowKind({
  find,
  view,
}: Omit<PaletteSessionRow, "sessionId">): "message" | "session" | "target" {
  if (view?.used) return "target";
  return find ? "message" : "session";
}

/** The identity of a session row. A session can have one row in each group. */
export function paletteSessionRowValue(session: PaletteSessionRow): string {
  return `${paletteSessionRowKind(session)}:${session.sessionId}`;
}
