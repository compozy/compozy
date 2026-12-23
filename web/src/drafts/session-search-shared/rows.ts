/** What the rows of the palette share: their values, their classes and the shelf word. */
import type { SessionPayload } from "@/systems/session/types";

export const rowValue = {
  session: (id: string) => `session:${id}`,
  message: (id: string) => `message:${id}`,
  target: (id: string) => `target:${id}`,
};

/** A result row. The selected one is a clear neutral plate in both themes. */
export const resultRowClass =
  "items-start gap-3 rounded-lg px-3 py-2.5 leading-none aria-selected:bg-bar-fill";

/** A one-line row: an action, a suggestion. */
export const lineRowClass =
  "h-10 gap-3 rounded-lg px-3 py-0 text-item-title leading-none aria-selected:bg-bar-fill";

/** Archived and Later are words, not a dimmed row. */
export function sessionPlace(session: SessionPayload): string | null {
  if (session.archived_at !== null) return "Archived";
  return session.later ? "Later" : null;
}
