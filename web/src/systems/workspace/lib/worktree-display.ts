import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/workspace";
import type {
  DiscoveredWorktreePayload,
  WorktreeDisplayState,
  WorktreePayload,
  WorktreesResponse,
} from "../types";

/** Terminal records the daemon keeps for audit but no surface lists. */
const HIDDEN_STATES = new Set(["removed", "dismissed"]);

/**
 * One row model for both adopted records and git-discovered checkouts, so every
 * surface renders the same vocabulary from one projection.
 */
export interface WorktreeNestEntry {
  key: string;
  kind: "worktree" | "discovered";
  displayState: WorktreeDisplayState;
  name: string;
  branch: string;
  path: string;
  /** Sort input. `null` means unknown, which always sorts last. */
  activityAt: string | null;
  selectable: boolean;
  /** Functional label for a row that cannot be selected. `null` when selectable. */
  inertReason: string | null;
  /** Only discovered rows advertise the adopt affordance. */
  adoptable: boolean;
  worktree: WorktreePayload | null;
  discovered: DiscoveredWorktreePayload | null;
}

/** Signal facts a worktree row shows; a record-less (discovered) row reads as clean and idle. */
export interface WorktreeSignalFacts {
  dirty: boolean | null;
  ahead: number | null;
  behind: number | null;
  agentActivity: string;
  origin: string;
  setupState: string;
  setupError?: string;
}

export function worktreeSignalFacts(worktree: WorktreePayload | null): WorktreeSignalFacts {
  return {
    dirty: worktree?.dirty ?? null,
    ahead: worktree?.ahead ?? null,
    behind: worktree?.behind ?? null,
    agentActivity: worktree?.agent_activity ?? "idle",
    origin: worktree?.origin ?? "",
    setupState: worktree?.setup_state ?? "none",
    setupError: worktree?.setup_error,
  };
}

/**
 * Removal is offered for an adopted worktree whose checkout is ready, and for
 * any discovered checkout — live or stale — which is removed by its Git path.
 */
export function canRemoveWorktree(entry: WorktreeNestEntry): boolean {
  if (entry.discovered) return true;
  return entry.worktree !== null && entry.displayState === "ready";
}

/**
 * A discovered entry Git reports as prunable: its checkout is gone, so removal
 * only clears Git's record. `unavailable` alone can be an unreadable directory
 * that still holds files, so it does not qualify.
 */
export function isStaleDiscovered(discovered: DiscoveredWorktreePayload): boolean {
  return discovered.stale;
}

/**
 * Maps the wire's lifecycle `state` onto the presentational vocabulary.
 * `error` is the presentation of a status read failure, which the wire keeps
 * distinct from the `failed` lifecycle state (TechSpec N-004) — merging them
 * would report a rolled-back creation as an unreadable checkout.
 */
export function toWorktreeDisplayState(
  worktree: Pick<WorktreePayload, "state">,
  statusReadFailed = false
): WorktreeDisplayState {
  if (statusReadFailed) return "error";
  switch (worktree.state) {
    case "ready":
      return "ready";
    case "pending":
    case "removing":
      return "pending";
    case "missing":
      return "missing";
    case "failed":
      return "failed";
    default:
      return "error";
  }
}

const INERT_REASONS = (locale: Locale): Partial<Record<WorktreeDisplayState, string>> => ({
  get pending() {
    return m.workspace_materializing_9({}, { locale });
  },
  get missing() {
    return m.workspace_directory_missing({}, { locale });
  },
  get failed() {
    return m.workspace_creation_failed({}, { locale });
  },
  get error() {
    return m.workspace_status_read_failed({}, { locale });
  },
});

function worktreeEntry(worktree: WorktreePayload, locale: Locale = getLocale()): WorktreeNestEntry {
  const displayState = toWorktreeDisplayState(worktree);
  const inertReason = INERT_REASONS(locale)[displayState] ?? null;
  return {
    key: worktree.id,
    kind: "worktree",
    displayState,
    name: worktree.name,
    branch: worktree.branch,
    path: worktree.path,
    activityAt: worktree.updated_at,
    selectable: inertReason === null,
    inertReason,
    adoptable: false,
    worktree,
    discovered: null,
  };
}

function discoveredEntry(discovered: DiscoveredWorktreePayload): WorktreeNestEntry {
  // Git reports prunable/absent checkouts; they are listed truthfully but cannot
  // be adopted, so they carry git's own reason rather than an invented one.
  const selectable = discovered.selectable && !discovered.unavailable;
  return {
    key: `discovered:${discovered.path}`,
    kind: "discovered",
    displayState: "discovered",
    name: discovered.name,
    branch: discovered.branch,
    path: discovered.path,
    activityAt: null,
    selectable,
    inertReason: selectable ? null : discovered.reason?.trim() || "unavailable",
    adoptable: selectable,
    worktree: null,
    discovered,
  };
}

export function toWorktreeNestEntries(
  listing: Pick<WorktreesResponse, "worktrees" | "discovered"> | undefined,
  locale: Locale = getLocale()
): WorktreeNestEntry[] {
  if (!listing) return [];
  const entries: WorktreeNestEntry[] = [];
  for (const worktree of listing.worktrees) {
    if (HIDDEN_STATES.has(worktree.state)) continue;
    entries.push(worktreeEntry(worktree, locale));
  }
  for (const discovered of listing.discovered) {
    entries.push(discoveredEntry(discovered));
  }
  return entries;
}
