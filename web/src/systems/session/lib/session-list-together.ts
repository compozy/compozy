import { LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";
import type { ProfileScopeParams } from "@/systems/profiles";
import type { DataScope } from "@/systems/workspace";

import { asListContext, withCatalogAncestors } from "./session-catalog-ancestors";
import type { ComputerSessionsSource } from "../hooks/use-computer-sessions-sources";
import { getSessionDisplayTitle } from "./session-display-title";
import { sessionBadgeSignal } from "./session-badge";
import type { SessionRowComputerInfo } from "./session-list-computer";
import {
  profileSessionGroups,
  projectSessionGroups,
  withInstanceProjectGroups,
  type SessionListGroupSpec,
} from "./session-list-groups";
import type { SessionListSort } from "./session-list-preferences";
import { sessionRowKey } from "./session-row-ref";
import type { SessionPayload } from "../types";

export interface TogetherFlatPageEntry {
  /** Exact continuation/source identity (e.g. `sourceCatalogKey(computerId, profileId)` or `computerId`). Defaults to `source.key`. */
  sourceKey?: string;
  /** Profile ID when this entry represents a single profile on `source`. */
  profileId?: string;
  source: ComputerSessionsSource;
  sessions: readonly SessionPayload[];
  /** Present when this read includes hierarchy context, even if the page has none. */
  ancestors?: readonly SessionPayload[];
  hasMore: boolean;
  nextCursor: string | null;
}

export interface TogetherMergedRow {
  session: SessionPayload;
  computerId: ComputerId;
  computerName: string;
  offline: boolean;
}

export interface NextTogetherComputer {
  sourceKey: string;
  profileId?: string;
  computerId: ComputerId;
  computerName: string;
  nextCursor: string | null;
}

interface TogetherFlatPage {
  rows: TogetherMergedRow[];
  next: NextTogetherComputer | null;
}

/**
 * Builds Together + Project groups (`project · computer`) from per-computer facets (`F6`, `N3`).
 * Groups with the same project name sit next to each other (this computer first, then registry
 * order), while User groups stay at the bottom. Never merges two computers into one group.
 */
export function buildTogetherProjectGroups(
  sources: readonly ComputerSessionsSource[],
  localLens: ProfileScopeParams
): SessionListGroupSpec[] {
  const groups: Array<{ group: SessionListGroupSpec; sourceIndex: number }> = [];
  for (let index = 0; index < sources.length; index++) {
    const source = sources[index]!;
    if (source.read !== "ok" && source.read !== "offline") continue;
    const input = {
      workspaces: source.workspaces,
      lens: source.isLocal ? localLens : { all_profiles: true as const },
      computerId: source.key,
      computerName: source.name,
      computerPlatform: source.computer.platform,
      computerIconKind: source.computer.iconKind,
      offline: source.read === "offline",
      qualifyKey: true,
    };
    const perComputer = withInstanceProjectGroups(
      projectSessionGroups(source.facets, input),
      source.residentWorkspaceIds ?? [],
      { ...input, ready: source.facets !== undefined }
    );
    for (const group of perComputer) {
      groups.push({ group, sourceIndex: index });
    }
  }
  groups.sort((left, right) => {
    const leftUser = left.group.scope.kind === "user";
    const rightUser = right.group.scope.kind === "user";
    if (leftUser !== rightUser) return leftUser ? 1 : -1;
    const leftName = (left.group.badge?.name ?? "").toLocaleLowerCase();
    const rightName = (right.group.badge?.name ?? "").toLocaleLowerCase();
    if (leftName !== rightName) return leftName.localeCompare(rightName);
    return left.sourceIndex - right.sourceIndex;
  });
  return groups.map(item => item.group);
}

/**
 * Builds Together + Profile groups (`profile · computer`) from per-computer facets (`Opus 3`, `Astra 9`).
 * Same-named profiles sit next to each other (this computer first, then registry order);
 * never merges two computers into one group.
 */
export function buildTogetherProfileGroups(
  sources: readonly ComputerSessionsSource[],
  scope: DataScope
): SessionListGroupSpec[] {
  const groups: Array<{ group: SessionListGroupSpec; sourceIndex: number }> = [];
  for (let index = 0; index < sources.length; index++) {
    const source = sources[index]!;
    if (source.read !== "ok" && source.read !== "offline") continue;
    const perComputer = profileSessionGroups(source.facets, {
      profiles: source.profiles ?? [],
      scope,
      matchedWorkspaceIds: source.matchedWorkspaceIds,
      computerId: source.key,
      computerName: source.name,
      computerPlatform: source.computer.platform,
      computerIconKind: source.computer.iconKind,
      offline: source.read === "offline",
      qualifyKey: true,
    });
    for (const group of perComputer) {
      groups.push({ group, sourceIndex: index });
    }
  }
  groups.sort((left, right) => {
    const leftName = (left.group.owner?.name ?? "").toLocaleLowerCase();
    const rightName = (right.group.owner?.name ?? "").toLocaleLowerCase();
    if (leftName !== rightName) return leftName.localeCompare(rightName);
    return left.sourceIndex - right.sourceIndex;
  });
  return groups.map(item => item.group);
}

function attentionRank(session: SessionPayload): number {
  const signal = sessionBadgeSignal(session.badge);
  if (signal.attention === "needs-you") return 0;
  if (signal.state === "failed") return 1;
  if (signal.state === "running") return 2;
  return 3;
}

function parseIso(value: string | null | undefined): number {
  if (!value) return 0;
  const parsed = Date.parse(value);
  return Number.isNaN(parsed) ? 0 : parsed;
}

/** A single computer (or `(computer, profile)` source) can advance its pages without reordering them. */
export function togetherPageTarget(
  entry: TogetherFlatPageEntry | undefined
): NextTogetherComputer | null {
  if (!entry?.hasMore || !entry.nextCursor || entry.source.read !== "ok") return null;
  const { source, nextCursor } = entry;
  return {
    sourceKey: entry.sourceKey ?? source.key,
    ...(entry.profileId !== undefined ? { profileId: entry.profileId } : {}),
    computerId: source.key,
    computerName: source.name,
    nextCursor,
  };
}

/**
 * Merges flat rows across computers using the window's active sort (`O1`, `O2`).
 * Returns the visible rows and the next computer to load from the same display keys.
 * - `attention`: badge rank (needs-you → failed → working → idle), then `updated_at` desc.
 * - `created`: `created_at` desc, then `updated_at` desc.
 * - `name`: display title with base sensitivity, then `updated_at` desc.
 * - otherwise (`last_activity` / fallback): `updated_at` desc.
 */
export function mergeTogetherFlatRows(
  entries: readonly TogetherFlatPageEntry[],
  sort: SessionListSort
): TogetherFlatPage {
  // Keep timestamp parsing, badge lookup and title normalization out of the comparator.
  const keyed: Array<{ row: TogetherMergedRow; key: TogetherSortKey }> = [];
  let next: NextTogetherComputer | null = null;
  let tailKey: TogetherSortKey | null = null;
  for (const entry of entries) {
    const target = togetherPageTarget(entry);
    // Catalog and display order can differ across pages. Bound each unfinished
    // computer by the last display key across all its loaded rows.
    const trackTail = entries.length > 1 && target !== null;
    let tail: TogetherSortKey | null = null;
    const offline = entry.source.read === "offline";
    for (const session of entry.sessions) {
      const row = {
        session,
        computerId: entry.source.key,
        computerName: entry.source.name,
        offline,
      };
      const key = togetherSortKey(row, sort);
      keyed.push({ row, key });
      if (trackTail && (!tail || compareTogetherKeys(key, tail) > 0)) tail = key;
    }
    // An empty page with a cursor advances first without hiding any loaded rows.
    if (target && (!next || (tailKey && (!tail || compareTogetherKeys(tail, tailKey) < 0)))) {
      next = target;
      tailKey = tail;
    }
  }
  keyed.sort((left, right) => compareTogetherKeys(left.key, right.key));
  // Upper bound includes every row tied with the frontier, even duplicate row keys.
  let end = keyed.length;
  if (tailKey) {
    let start = 0;
    while (start < end) {
      const mid = Math.floor((start + end) / 2);
      if (compareTogetherKeys(keyed[mid]!.key, tailKey) > 0) end = mid;
      else start = mid + 1;
    }
  }
  const visible: TogetherMergedRow[] = [];
  for (let i = 0; i < end; i++) visible.push(keyed[i]!.row);
  return { rows: includeTogetherAncestors(entries, visible, keyed), next };
}

function includeTogetherAncestors(
  entries: readonly TogetherFlatPageEntry[],
  visible: TogetherMergedRow[],
  keyed: readonly { row: TogetherMergedRow }[]
) {
  const hierarchyEntries = entries.filter(entry => entry.ancestors !== undefined);
  if (hierarchyEntries.length === 0) return visible;
  const context = hierarchyEntries.flatMap(entry =>
    (entry.ancestors ?? []).map(session => ({
      session: asListContext(session),
      computerId: entry.source.key,
      computerName: entry.source.name,
      offline: entry.source.read === "offline",
    }))
  );
  // A parent can be ranked on its own computer's page and deferred by the shared frontier.
  for (let i = visible.length; i < keyed.length; i++) context.push(keyed[i]!.row);
  return withCatalogAncestors(visible, context, row => row.session);
}

/** The fields one row sorts by under the window sort, read once per row. */
interface TogetherSortKey {
  rank: number;
  created: number;
  title: string;
  updated: number;
  computerId: string;
  sessionId: string;
}

// Orders titles as `localeCompare(other, undefined, { sensitivity: "base" })` does.
const titleCollator = new Intl.Collator(undefined, { sensitivity: "base" });

function togetherSortKey(
  row: Pick<TogetherMergedRow, "session" | "computerId">,
  sort: SessionListSort
): TogetherSortKey {
  return {
    rank: sort === "attention" ? attentionRank(row.session) : 0,
    created: sort === "created" ? parseIso(row.session.created_at) : 0,
    title: sort === "name" ? getSessionDisplayTitle(row.session) : "",
    updated: parseIso(row.session.updated_at),
    computerId: row.computerId,
    sessionId: row.session.id,
  };
}

function compareTogetherKeys(left: TogetherSortKey, right: TogetherSortKey): number {
  return (
    left.rank - right.rank ||
    right.created - left.created ||
    (left.title !== right.title && titleCollator.compare(left.title, right.title)) ||
    right.updated - left.updated ||
    left.computerId.localeCompare(right.computerId) ||
    left.sessionId.localeCompare(right.sessionId)
  );
}

/** Builds a computer-qualified provenance map for Together + None flat rows (`P6`, `U5`). */
export function buildTogetherComputerMap(
  entries: readonly TogetherFlatPageEntry[]
): Map<string, SessionRowComputerInfo> {
  const map = new Map<string, SessionRowComputerInfo>();
  for (const entry of entries) {
    if (entry.source.key === LOCAL_COMPUTER_ID) continue;
    const info: SessionRowComputerInfo = {
      id: entry.source.key,
      name: entry.source.name,
      platform: entry.source.computer.platform,
      iconKind: entry.source.computer.iconKind,
      offline: entry.source.read === "offline",
      canOperate: entry.source.canOperate,
    };
    for (const session of [...entry.sessions, ...(entry.ancestors ?? [])]) {
      map.set(sessionRowKey({ computerId: entry.source.key, sessionId: session.id }), info);
    }
  }
  return map;
}
