import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_list";

import type { SessionLabelCatalog } from "@/data/session-actions";
import type { SessionProjectOption, SessionSummary } from "@/data/sessions";
import type { ComputerSnapshot } from "@/data/types";

import {
  deriveComputerStatus,
  presentComputerStatus,
  type ComputerStatus,
} from "../../computers/computer-status";
import type { ComputersListState } from "../../computers/computers-list";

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
  /** The label groups of the computer. Absent until the computer or the cache gives them. */
  labelCatalog?: SessionLabelCatalog | null;
  /** Every project of the computer, in its order. Absent until the computer answers. */
  projects?: readonly SessionProjectOption[];
  /** More sessions need the user or work now than the phone loaded. */
  moreActive?: boolean;
  /** Active sessions and always-on agents of the profiles that the list leaves out. */
  otherProfiles?: readonly SessionSummary[];
  /** The names of the profiles that have a session on the computer. */
  profiles?: readonly string[];
  /** The computer has too many sessions to know every profile. */
  moreProfiles?: boolean;
}

/** A session that the phone loaded, also one of a profile that the list leaves out. */
export const loadedSession = (
  { sessions, otherProfiles = [] }: Pick<ComputerSessions, "sessions" | "otherProfiles">,
  id: string
): SessionSummary | undefined =>
  sessions.find(session => session.id === id) ?? otherProfiles.find(session => session.id === id);

export type SessionsListState =
  | { status: "loading" }
  /** Neither the account nor the cache answered. */
  | { status: "error" }
  | { status: "ready"; computers: ComputerSessions[] };

/** States where the phone may use the computer but cannot reach it now. The old rows stay. */
const LAST_KNOWN: ReadonlySet<ComputerStatus> = new Set([
  "offline",
  "connecting",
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

/** A linked computer can refuse phone access. Keep its name and status without exposing its rows. */
export function selectedComputer(
  id: string | undefined,
  account: ComputersListState,
  list: SessionsListState
): { blocked?: ComputerSnapshot; preferredId?: string } {
  if (!id || account.status !== "ready") return {};
  const selected = account.snapshots.find(snapshot => snapshot.computer.id === id);
  if (!selected) return {};
  const access = computerListAccess(selected);
  if (access === "none") return { blocked: selected };
  const live =
    access === "live" &&
    list.status === "ready" &&
    list.computers.some(entry => entry.computer.computer.id === id && entry.live);
  return live ? { preferredId: id } : {};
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
