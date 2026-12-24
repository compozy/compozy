/**
 * Operator preferences for every session list surface: how rows are ordered and
 * how they group.
 *
 * Both persist per operator through the daemon's `[shell.sessions]` config
 * section, so the choice survives a reload, a restart, and a second client —
 * and round-trips with `compozy config get/set shell.sessions.*` like every
 * other setting. The vocabulary below mirrors `internal/config/shell.go`
 * exactly; the daemon validates it and rejects anything else. Breadth is not a
 * list preference: the topbar globe owns it (ADR-004).
 */

import type { SessionListShelf } from "./session-list-shelf";

export const SESSION_LIST_SORTS = [
  "created",
  "name",
  "last_activity",
  "attention",
  "manual",
] as const;
export const SESSION_LIST_GROUP_BYS = ["none", "project", "profile"] as const;
/** With remote computers in view: one merged list, or one section per computer. */
export const SESSION_LIST_COMPUTER_LAYOUTS = ["together", "separate"] as const;
/** Where always-on agents render: rows among sessions, an avatar strip, or a header drawer. */
export const SESSION_LIST_ALWAYS_ON_PLACEMENTS = ["inline", "strip", "drawer"] as const;

export type SessionListSort = (typeof SESSION_LIST_SORTS)[number];
export type SessionListGroupBy = (typeof SESSION_LIST_GROUP_BYS)[number];
export type SessionListComputerLayout = (typeof SESSION_LIST_COMPUTER_LAYOUTS)[number];
export type SessionListAlwaysOnPlacement = (typeof SESSION_LIST_ALWAYS_ON_PLACEMENTS)[number];

export interface SessionListPreferences {
  sort: SessionListSort;
  groupBy: SessionListGroupBy;
  computers: SessionListComputerLayout;
  alwaysOn: SessionListAlwaysOnPlacement;
}

/**
 * Calm defaults: newest created first, grouped by project, computers in separate
 * sections. Project grouping renders only under All projects, so one project's
 * list stays flat.
 */
export const DEFAULT_SESSION_LIST_PREFERENCES: SessionListPreferences = {
  sort: "created",
  groupBy: "project",
  computers: "separate",
  alwaysOn: "inline",
};

const SORTS: ReadonlySet<string> = new Set(SESSION_LIST_SORTS);
const GROUP_BYS: ReadonlySet<string> = new Set(SESSION_LIST_GROUP_BYS);
const COMPUTER_LAYOUTS: ReadonlySet<string> = new Set(SESSION_LIST_COMPUTER_LAYOUTS);
const ALWAYS_ON_PLACEMENTS: ReadonlySet<string> = new Set(SESSION_LIST_ALWAYS_ON_PLACEMENTS);

export function toSessionListSort(value: string | null | undefined): SessionListSort {
  return value !== null && value !== undefined && SORTS.has(value)
    ? (value as SessionListSort)
    : DEFAULT_SESSION_LIST_PREFERENCES.sort;
}

export function toSessionListGroupBy(value: string | null | undefined): SessionListGroupBy {
  return value !== null && value !== undefined && GROUP_BYS.has(value)
    ? (value as SessionListGroupBy)
    : DEFAULT_SESSION_LIST_PREFERENCES.groupBy;
}

export function toSessionListComputerLayout(
  value: string | null | undefined
): SessionListComputerLayout {
  return value !== null && value !== undefined && COMPUTER_LAYOUTS.has(value)
    ? (value as SessionListComputerLayout)
    : DEFAULT_SESSION_LIST_PREFERENCES.computers;
}

export function toSessionListAlwaysOnPlacement(
  value: string | null | undefined
): SessionListAlwaysOnPlacement {
  return value !== null && value !== undefined && ALWAYS_ON_PLACEMENTS.has(value)
    ? (value as SessionListAlwaysOnPlacement)
    : DEFAULT_SESSION_LIST_PREFERENCES.alwaysOn;
}

/** Which aggregate axes the list is reading; each one unlocks its own grouping. */
export interface SessionListBreadth {
  allProjects: boolean;
  allProfiles: boolean;
}

/** Group-by options offered now: `project` only under All projects, `profile` only under All profiles. */
export function availableSessionListGroupBys(
  breadth: SessionListBreadth
): readonly SessionListGroupBy[] {
  return SESSION_LIST_GROUP_BYS.filter(
    value =>
      value === "none" ||
      (value === "project" && breadth.allProjects) ||
      (value === "profile" && breadth.allProfiles)
  );
}

/** The grouping that renders: an inapplicable stored value renders flat, unchanged in storage. */
export function effectiveSessionListGroupBy(
  stored: SessionListGroupBy,
  breadth: SessionListBreadth
): SessionListGroupBy {
  return availableSessionListGroupBys(breadth).includes(stored) ? stored : "none";
}

/**
 * The order a query is served: manual order lives in one (workspace, profile)
 * pair's folders, so any wider query reads `last_activity` instead. Unpartitioned
 * shelf readers use `last_activity` so manual folder-first order does not
 * starve the root. Partitioned list readers keep Manual on every shelf.
 */
export function sessionListSortParam(
  sort: SessionListSort,
  context: { singlePair?: boolean; shelved?: boolean } = {}
): SessionListSort {
  const manualApplies = (context.singlePair ?? true) && !context.shelved;
  return sort === "manual" && !manualApplies ? "last_activity" : sort;
}

type SessionBoardSort = Exclude<SessionListSort, "manual">;

/**
 * Sorts the board offers. Manual order is the List's drag order inside one
 * project and profile's folders; it has no meaning across board columns.
 */
export const SESSION_BOARD_SORTS: readonly SessionBoardSort[] = SESSION_LIST_SORTS.filter(
  (sort): sort is SessionBoardSort => sort !== "manual"
);

/** The order board columns read: a stored `manual` reads `last_activity`, unchanged in storage. */
export function sessionBoardSort(sort: SessionListSort): SessionBoardSort {
  return sort === "manual" ? "last_activity" : sort;
}

/**
 * Subagent sessions stay out of the sidebar page (ADR-005): the parent row
 * carries their chip. A search widens the population so matching subagents
 * appear, nested under their parent. The Archived shelf widens it too: an archived
 * subagent of an active parent is listed there like an archived child session,
 * because its parent's list hides archived subagents.
 */
export function sessionListSubagentsParam(
  search: string | undefined,
  shelf?: SessionListShelf
): "include" | "exclude" {
  return search?.trim() || shelf === "archive" ? "include" : "exclude";
}
