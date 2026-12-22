import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_list";

import type { SessionSummary } from "@/data/sessions";
import type { ComputerSnapshot } from "@/data/types";

import {
  deriveComputerStatus,
  presentComputerStatus,
  type ComputerStatus,
} from "../../computers/computer-status";

/** The loaded sessions of one computer. */
export interface ComputerSessions {
  computer: ComputerSnapshot;
  sessions: SessionSummary[];
  /** Parents of the sessions above that the list itself leaves out, such as an archived one. */
  ancestors?: SessionSummary[];
  /** The computer answers now. Without it, the rows are the last known state. */
  live: boolean;
  /** False until the computer or the cache gives the first rows. */
  loaded?: boolean;
  nextCursor: string | null;
}

export type SessionsListState =
  | { status: "loading" }
  /** Neither the account nor the cache answered. */
  | { status: "error" }
  | { status: "ready"; computers: ComputerSessions[] };

/** States where the phone may use the computer but cannot reach it now. The old rows stay. */
const LAST_KNOWN: ReadonlySet<ComputerStatus> = new Set([
  "offline",
  "route_starting",
  "route_failed",
  "cannot_connect",
]);

export type ComputerListAccess = "live" | "last_known" | "none";

/** How the session list uses a computer. A computer that refuses this phone shows no rows. */
export function computerListAccess(snapshot: ComputerSnapshot): ComputerListAccess {
  const status = deriveComputerStatus(snapshot);
  if (status === "online") return "live";
  return LAST_KNOWN.has(status) ? "last_known" : "none";
}

/** The status line of a computer that does not answer. Null while it does. */
export function staleLabelOf(
  { computer, live }: Pick<ComputerSessions, "computer" | "live">,
  now: Date,
  locale: Locale
): string | null {
  if (live) return null;
  const { status, line } = presentComputerStatus(computer, now, locale);
  // The account can still say "online" when the last read of the computer failed.
  return status === "online" ? m.mobile_list_cant_connect({}, { locale }) : line;
}
