import { createContext } from "react";

import type { SessionPayload } from "../types";

/**
 * How the list around a row reads: the Archived shelf, and whether the Filter narrows it. Rows
 * and threads read it from the list root, so every path (flat, grouped, by computer) agrees.
 */
export interface SessionListLook {
  /** The Archived shelf: threads fold by default, and only a row that is not archived says so. */
  archive: boolean;
  /** The Later shelf: every row is in Later, so no row says so. */
  later: boolean;
  /** A Filter facet narrows the list: a context thread opens on its matches. */
  filtering: boolean;
}

export const SessionListLookContext = createContext<SessionListLook>({
  archive: false,
  later: false,
  filtering: false,
});

/**
 * A row read only to hold rows of the list: a parent outside the archive or the Filter. Only the
 * archive and a filtered list read such ancestors (`ancestor_scope=thread`); elsewhere an
 * ancestor is a listed row ranked on a later page.
 */
export function isSessionListContextRow(session: SessionPayload, look: SessionListLook): boolean {
  return session.listContext === true && (look.archive || look.filtering);
}
