import { isRemoteComputerId } from "@/lib/computer-scope";
import { sessionRowKey } from "@/systems/session/lib/session-row-ref";

import type { OsPaletteSessionResult } from "../hooks/use-os-palette-entities";

type PaletteSessionRow = Pick<OsPaletteSessionResult, "sessionId" | "computerId" | "find" | "view">;

/** What found the session: its title, a sentence, or a file or a command that it used. */
export function paletteSessionRowKind({
  find,
  view,
}: Pick<PaletteSessionRow, "find" | "view">): "message" | "session" | "target" {
  if (view?.used) return "target";
  return find ? "message" : "session";
}

/**
 * The identity of a session row. A session can have one row in each group, and two computers can
 * have a session with the same id.
 */
export function paletteSessionRowValue(session: PaletteSessionRow): string {
  const key = sessionRowKey(session);
  // The value is also an attribute that a selector reads, and the separator of the key cannot be
  // in a selector.
  const identity = isRemoteComputerId(session.computerId) ? encodeURIComponent(key) : key;
  return `${paletteSessionRowKind(session)}:${identity}`;
}
