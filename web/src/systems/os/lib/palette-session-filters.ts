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
import { SESSION_BADGES, toSessionBadge, type SessionPayload } from "@/systems/session";

import { attentionBand } from "./attention-order";

export const PALETTE_SESSION_FILTER_IDS = [
  "all",
  "needs-you",
  "working",
  "finished",
  "idle",
] as const;

export type PaletteSessionFilterId = (typeof PALETTE_SESSION_FILTER_IDS)[number];

/** What a state filter reads. A session with a state that is not known has no badge. */
export type PaletteSessionState = Partial<Pick<SessionPayload, "badge">>;

export interface PaletteSessionFilter {
  readonly id: PaletteSessionFilterId;
  readonly label: (locale: Locale) => string;
  /** Names the filter in the empty state, so a zero match says what it means. */
  readonly emptyMessage: (locale: Locale) => string;
  matches(session: PaletteSessionState, locale: Locale): boolean;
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

/** Use the same badge dictionary for the daemon query and for older linked computers. */
export function paletteSearchBadge(id: PaletteSessionFilterId, locale: Locale) {
  if (id === "all") return undefined;
  const filter = paletteSessionFilter(id);
  return SESSION_BADGES.filter(badge => filter.matches({ badge }, locale)).join(",");
}

export type PaletteSessionFilterCounts = Record<PaletteSessionFilterId, number>;

/**
 * Chip counts over the whole scope, never over the rendered page — a count that
 * only described what fits on screen would send the operator looking for
 * sessions the chip already promised.
 */
export function paletteSessionFilterCounts(
  sessions: readonly PaletteSessionState[],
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

/**
 * The filters that a list can offer: All, and each state that it has. One state alone gives
 * nothing to choose, so the list offers no filter. The active one stays, so that it can be left.
 */
export function paletteSessionFilterChoices(
  counts: PaletteSessionFilterCounts | undefined,
  active: PaletteSessionFilterId
): readonly PaletteSessionFilter[] {
  if (counts === undefined) return [];
  const choices = PALETTE_SESSION_FILTER_LIST.filter(
    ({ id }) => id === "all" || id === active || counts[id] > 0
  );
  return choices.length > 2 || active !== "all" ? choices : [];
}
