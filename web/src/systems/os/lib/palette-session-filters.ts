import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/shell_commands";
/**
 * The palette Sessions view's state chips — Herdr's navigator filters in
 * palette form.
 *
 * Every predicate reads the one badge dictionary through `attentionBand`, so a
 * chip can never disagree with the mark rendered on its own rows. The Idle chip
 * is the one that does not simply take a band: `attentionBand`'s fourth band is
 * `rest`, which also holds `hung`, `unhealthy`, `stopped` and `unknown`.
 * Labelling that "Idle" would be a lie about four states, so Idle means exactly
 * the `idle` badge and everything else in the band stays reachable under All —
 * the same deal Herdr's `i` filter makes.
 */
import { getSessionDisplayTitle, toSessionBadge, type SessionPayload } from "@/systems/session";

import type { OsPaletteSessionResult } from "../hooks/use-os-palette-entities";

import { attentionBand } from "./attention-order";

export const PALETTE_SESSION_FILTER_IDS = [
  "all",
  "needs-you",
  "working",
  "finished",
  "idle",
] as const;

export type PaletteSessionFilterId = (typeof PALETTE_SESSION_FILTER_IDS)[number];

export interface PaletteSessionFilter {
  readonly id: PaletteSessionFilterId;
  readonly label: (locale: Locale) => string;
  /** Names the filter in the empty state, so a zero match says what it means. */
  readonly emptyMessage: (locale: Locale) => string;
  matches(session: SessionPayload, locale: Locale): boolean;
}

export const PALETTE_SESSION_FILTERS = {
  all: {
    id: "all",
    label: locale => m.shell_commands_all({}, { locale }),
    emptyMessage: locale => m.shell_commands_no_sessions_in_this_project_yet({}, { locale }),
    matches: () => true,
  },
  "needs-you": {
    id: "needs-you",
    label: locale => m.shell_commands_needs_you_3({}, { locale }),
    emptyMessage: locale => m.shell_commands_no_session_needs_you_right_now({}, { locale }),
    matches: (session, locale) => attentionBand(session.badge, locale) === "needs-you",
  },
  working: {
    id: "working",
    label: locale => m.shell_commands_working({}, { locale }),
    emptyMessage: locale => m.shell_commands_nothing_is_running_right_now({}, { locale }),
    matches: (session, locale) => attentionBand(session.badge, locale) === "working",
  },
  finished: {
    id: "finished",
    label: locale => m.shell_commands_finished_2({}, { locale }),
    emptyMessage: locale => m.shell_commands_nothing_finished_right_now({}, { locale }),
    matches: (session, locale) => attentionBand(session.badge, locale) === "finished",
  },
  idle: {
    id: "idle",
    label: locale => m.shell_commands_idle({}, { locale }),
    emptyMessage: locale => m.shell_commands_no_idle_sessions_right_now({}, { locale }),
    matches: session => toSessionBadge(session.badge) === "idle",
  },
} as const satisfies Record<PaletteSessionFilterId, PaletteSessionFilter>;

/** Chip order, left to right. */
export const PALETTE_SESSION_FILTER_LIST: readonly PaletteSessionFilter[] =
  PALETTE_SESSION_FILTER_IDS.map(id => PALETTE_SESSION_FILTERS[id]);

export function paletteSessionFilter(id: PaletteSessionFilterId): PaletteSessionFilter {
  return PALETTE_SESSION_FILTERS[id];
}

export type PaletteSessionFilterCounts = Record<PaletteSessionFilterId, number>;

/**
 * Chip counts over the whole scope, never over the rendered page — a count that
 * only described what fits on screen would send the operator looking for
 * sessions the chip already promised.
 */
export function paletteSessionFilterCounts(
  sessions: readonly SessionPayload[],
  locale: Locale = getLocale()
): PaletteSessionFilterCounts {
  const counts = { all: 0, "needs-you": 0, working: 0, finished: 0, idle: 0 };
  for (const session of sessions) {
    for (const filter of PALETTE_SESSION_FILTER_LIST) {
      if (filter.matches(session, locale)) counts[filter.id] += 1;
    }
  }
  return counts;
}

/** Typing narrows by what the row shows: its title and its agent. */
export function matchesPaletteSessionQuery(
  session: SessionPayload,
  query: string,
  locale: Locale = getLocale()
): boolean {
  const needle = query.trim().toLowerCase();
  if (needle === "") return true;
  const title = getSessionDisplayTitle(session, undefined, locale).toLowerCase();
  const agent = (session.agent_name ?? "").toLowerCase();
  return title.includes(needle) || agent.includes(needle);
}

export function filterPaletteSessions(
  sessions: readonly SessionPayload[],
  filterId: PaletteSessionFilterId,
  query: string,
  locale: Locale = getLocale()
): SessionPayload[] {
  const filter = paletteSessionFilter(filterId);
  return sessions.filter(
    session => filter.matches(session, locale) && matchesPaletteSessionQuery(session, query, locale)
  );
}

/** Retain the previous session page while its replacement query is pending. */
/**
 * The server searched facts the ranker can't see, such as a linked PR number or branch. Ranking
 * orders the rows it can read; every other row the server returned follows it, never dropped.
 */
export function keepServerSessions(
  ranked: { rows: readonly OsPaletteSessionResult[]; total: number },
  rows: readonly OsPaletteSessionResult[],
  /** Absent without ranking signals. */
  cap: number | undefined
): { rows: readonly OsPaletteSessionResult[]; total: number } {
  const seen = new Set(ranked.rows.map(row => row.sessionId));
  const rest = rows.filter(row => !seen.has(row.sessionId));
  // Rows ranking cut for the cap are back in `rest`, so `ranked.total` would count them twice.
  return { rows: [...ranked.rows, ...rest].slice(0, cap), total: ranked.rows.length + rest.length };
}

export function composePaletteSessionPage(
  previousRows: readonly OsPaletteSessionResult[],
  ranked: { rows: readonly OsPaletteSessionResult[]; total: number },
  searchPending: boolean,
  paging: boolean
) {
  const busy = searchPending || paging;
  const rows = busy ? previousRows : ranked.rows;
  return {
    sessions: rows.map(session => ({ ...session, busy })),
    sessionTotal: busy ? previousRows.length : ranked.total,
  };
}
