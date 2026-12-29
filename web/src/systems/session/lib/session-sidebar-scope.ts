import { isRemoteComputerId, normalizeComputerId, type ComputerId } from "@/lib/computer-scope";
import {
  SESSION_LIST_ALWAYS_ON_PLACEMENTS,
  SESSION_LIST_COMPUTER_LAYOUTS,
  SESSION_LIST_GROUP_BYS,
  SESSION_LIST_SORTS,
  type SessionListAlwaysOnPlacement,
  type SessionListComputerLayout,
  type SessionListGroupBy,
  type SessionListSort,
} from "./session-list-preferences";
import { normalizeSessionBoardDrawerWidth } from "./session-board-drawer-width";
import {
  DEFAULT_SESSION_LIST_FILTERS,
  normalizedSessionListFilters,
  type SessionListFilterState,
} from "./session-list-filter";
import { normalizeSessionLabelViews } from "./session-labels-view-state";
import type { SessionLabelViewState } from "./session-labels-types";
import { normalizeSessionSidebarWidth } from "./session-sidebar-width";

/** The session window body: the list + transcript, the sessions board, or the map of the computers. */
export const SESSION_WINDOW_VIEW_MODES = ["list", "kanban", "map"] as const;
export type SessionWindowViewMode = (typeof SESSION_WINDOW_VIEW_MODES)[number];

/** Per-window computer filter: every enabled computer (`all`), this computer (`local`), or a remote id. */
export type SessionWindowComputerScope = "all" | "local" | (string & {});

/**
 * The window's last Collapse all, Expand groups or Expand all; `null` until the operator uses one.
 * It is the default of every fold, loaded or not, so it also reaches rows and groups read later. A
 * fold flag stored afterwards is an exception to it. `groups` (#1846) opens folders and groups like
 * `expanded` and folds child session lists like `collapsed`.
 */
export type SessionFoldAll = "collapsed" | "groups" | "expanded" | null;

export const SESSION_FOLD_ALLS = [
  "groups",
  "expanded",
  "collapsed",
] as const satisfies readonly Exclude<SessionFoldAll, null>[];

/** A fold answers for any id: flags alone cannot name what `foldAll` covers. */
export type SessionFoldSet = Pick<ReadonlySet<string>, "has">;

/**
 * Child-session folds. `has` answers for a branch that starts open. `hasFoldedByDefault` answers
 * for a branch whose rows fold by default (`annotation.fold`): only a stored open or Expand all
 * opens it. A set without it folds such a branch.
 */
export interface SessionThreadFoldSet extends SessionFoldSet {
  hasFoldedByDefault?: (id: string) => boolean;
  /** A search narrows the list: a server-searched thread's child rows are matches to show. */
  filtering?: boolean;
  /**
   * Present while a Filter facet narrows the list: a thread led by a context row (a parent shown
   * only for its matches) opens on them, so only a fold by hand closes it.
   */
  hasContext?: (id: string) => boolean;
  /**
   * A filtered list: subagent rows are the list's matches, so they fold with their thread, except
   * the one on screen. The archive keeps them out of the fold: it lists only a subagent whose parent
   * is not archived, and that parent's subagent list hides archived rows.
   */
  foldsSubagents?: boolean;
  /** The row key of the session on screen: a folded subagent thread keeps this one row. */
  current?: string;
}

/**
 * Open subagent lists. After Expand all a row with no child sessions opens its subagents
 * (`whenChildless`); a row with both keeps its children, since one list shows at a time.
 */
export interface SessionSubagentFolds extends SessionFoldSet {
  whenChildless?: SessionFoldSet;
}

/**
 * One window's sessions presentation. Per-window by design: two session
 * windows side by side open, close, collapse, resize, and switch views independently.
 */
export interface SessionSidebarScopeState {
  /** The rail is open until the operator closes it in this window. */
  open: boolean;
  /**
   * Child sessions start unfolded on the active list and folded in the archive; a fold is
   * remembered per root session id (`false` keeps a thread open).
   */
  collapsedThreads: Record<string, boolean>;
  /**
   * Subagent lists start closed; an open one is remembered per parent session
   * id. Opening it folds the children, so `collapsedThreads` alone still says
   * which child rows are on screen.
   */
  subagentThreads: Record<string, boolean>;
  /** Folders start expanded; a collapse is remembered per folder id. */
  collapsedFolders: Record<string, boolean>;
  /**
   * Group-by groups start expanded; a collapse is remembered per group id,
   * which the list qualifies with its scope, profile lens, and grouping.
   */
  collapsedGroups: Record<string, boolean>;
  /**
   * The rail width the operator dragged to in this window, in pixels. `null`
   * follows the default, so a reset tracks it.
   */
  width: number | null;
  /**
   * The board's session drawer width in this window (#1052). `null` follows the default; the
   * last width dragged anywhere seeds windows that never chose one.
   */
  drawerWidth: number | null;
  /** List | Kanban (US-011). Window-only: new windows always open in List. */
  view: SessionWindowViewMode;
  /** The board's "Hide child sessions" filter: on until turned off, remembered per window. */
  hideChildren: boolean;
  /**
   * Board columns start expanded; a fold is remembered per column id and applies to every
   * swimlane of this window's board (#1075). Window-only, like the board's filter.
   */
  collapsedBoardColumns: Record<string, boolean>;
  /**
   * Session order and grouping, shared by this window's List and Kanban. `null`
   * until the operator picks one here: the window then follows the daemon's
   * `shell.sessions` value, which only seeds windows and never couples them.
   */
  sort: SessionListSort | null;
  groupBy: SessionListGroupBy | null;
  /**
   * How remote computers share this window: `separate` or `together`. `null` follows the daemon's
   * `shell.sessions.computers` seed, which defaults to `separate`. Window-only.
   */
  computers: SessionListComputerLayout | null;
  /**
   * Where always-on agents render in this window's List. `null` follows the daemon's
   * `shell.sessions.always_on` seed, which defaults to `inline`. Window-only, like `computers`.
   */
  alwaysOn: SessionListAlwaysOnPlacement | null;
  /**
   * Open always-on drawers, keyed by the same qualified group id as `collapsedGroups` (a
   * headerless list keys its one drawer by the list scope). Drawers start closed, so only an open
   * one is stored. Expand all / Collapse all never write it.
   */
  alwaysOnDrawers: Record<string, boolean>;
  /**
   * Which computer this window shows: `"all"`, `"local"`, or a remote computer id. Window-only:
   * remembered per window, never seeds a new window (Q6).
   */
  computerScope: SessionWindowComputerScope;
  /**
   * Project grouping lists every registered project, even one with no sessions
   * in the current view (#1085). Off by default: only projects with sessions show.
   */
  showEmptyProjects: boolean;
  /**
   * The list's Filter: Type, Agent, Model, Project and Automation runs. Automation runs is the
   * former "Show automation runs" (#1355), which the board's View options still sets. Window-only,
   * like the board's filter.
   */
  filters: SessionListFilterState;
  /** Collapse all / Expand groups / Expand all, shared by this window's List and Kanban. */
  foldAll: SessionFoldAll;
  /**
   * Per-window label filters, sort/group/column axes and folds (`_spec.md` §Web state and live updates),
   * keyed by computer scope + profile lens so switching Separate ↔ Together keeps the same filters.
   */
  labelViews: Record<string, SessionLabelViewState>;
}

export const DEFAULT_SCOPE_STATE: SessionSidebarScopeState = {
  open: true,
  collapsedThreads: {},
  subagentThreads: {},
  collapsedFolders: {},
  collapsedGroups: {},
  width: null,
  drawerWidth: null,
  view: "list",
  hideChildren: true,
  collapsedBoardColumns: {},
  sort: null,
  groupBy: null,
  computers: null,
  alwaysOn: null,
  alwaysOnDrawers: {},
  computerScope: "all",
  showEmptyProjects: false,
  filters: DEFAULT_SESSION_LIST_FILTERS,
  foldAll: null,
  labelViews: {},
};

export function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

export function normalizedCollapsedFlags(value: unknown): Record<string, boolean> {
  if (!isRecord(value)) {
    return {};
  }
  return Object.fromEntries(
    Object.entries(value).filter(
      (entry): entry is [string, boolean] => typeof entry[1] === "boolean"
    )
  );
}

export function normalizedScopeState(value: unknown): SessionSidebarScopeState {
  if (!isRecord(value)) {
    return DEFAULT_SCOPE_STATE;
  }
  return {
    open: typeof value.open === "boolean" ? value.open : DEFAULT_SCOPE_STATE.open,
    collapsedThreads: normalizedCollapsedFlags(value.collapsedThreads),
    subagentThreads: normalizedCollapsedFlags(value.subagentThreads),
    collapsedFolders: normalizedCollapsedFlags(value.collapsedFolders),
    collapsedGroups: normalizedCollapsedFlags(value.collapsedGroups),
    width: normalizeSessionSidebarWidth(value.width),
    drawerWidth: normalizeSessionBoardDrawerWidth(value.drawerWidth),
    view: oneOf(SESSION_WINDOW_VIEW_MODES, value.view) ?? DEFAULT_SCOPE_STATE.view,
    // Absent in blobs written before #1118: the default (on) holds. A stored `false` stays, even
    // though the old default wrote it for every window: it cannot be told from a real choice.
    hideChildren:
      typeof value.hideChildren === "boolean"
        ? value.hideChildren
        : DEFAULT_SCOPE_STATE.hideChildren,
    collapsedBoardColumns: normalizedCollapsedFlags(value.collapsedBoardColumns),
    sort: oneOf(SESSION_LIST_SORTS, value.sort),
    groupBy: oneOf(SESSION_LIST_GROUP_BYS, value.groupBy),
    computers: oneOf(SESSION_LIST_COMPUTER_LAYOUTS, value.computers),
    // Absent in blobs written before #2471; an unknown value follows the daemon seed.
    alwaysOn: oneOf(SESSION_LIST_ALWAYS_ON_PLACEMENTS, value.alwaysOn),
    alwaysOnDrawers: normalizedCollapsedFlags(value.alwaysOnDrawers),
    computerScope: normalizedComputerScope(value.computerScope),
    // Absent in blobs written before #1085: the default (off) holds.
    showEmptyProjects: value.showEmptyProjects === true,
    // Blobs written before the Filter stored only `showAutomation` (#1355): it becomes the
    // Automation runs facet. Absent in blobs written before #1355: the default (off) holds.
    filters: normalizedSessionListFilters(value.filters, value.showAutomation),
    // Absent in blobs written before #1132: every fold keeps its own flag.
    foldAll: oneOf(SESSION_FOLD_ALLS, value.foldAll),
    // Additive decode for pre-feature windows (`_spec.md` §Web state and live updates).
    labelViews: normalizeSessionLabelViews(value.labelViews),
  };
}

export function normalizedComputerScope(value: unknown): SessionWindowComputerScope {
  if (typeof value !== "string") return DEFAULT_SCOPE_STATE.computerScope;
  const trimmed = value.trim();
  return trimmed === "" ? DEFAULT_SCOPE_STATE.computerScope : trimmed;
}

/** Fold key for a computer section (List) or band (Kanban). */
export function computerFoldKey(computerId: ComputerId): string {
  return `computer:${normalizeComputerId(computerId)}`;
}

/** Fold key for one project on one computer (List + Kanban, N9). */
export function projectComputerFoldKey(computerId: ComputerId, workspaceId: string): string {
  const normalized = normalizeComputerId(computerId);
  return isRemoteComputerId(normalized)
    ? `project:${normalized}:${workspaceId}`
    : `project:${workspaceId}`;
}

/** Fold key for one profile on one computer (List + Kanban, Together + Separate). */
export function profileComputerFoldKey(computerId: ComputerId, profileId: string): string {
  const normalized = normalizeComputerId(computerId);
  return isRemoteComputerId(normalized)
    ? `profile:${normalized}:${profileId}`
    : `profile:${profileId}`;
}

/** Fold key for a folder on a specific computer (local keeps bare id; remote prefixes computer). */
export function folderComputerFoldKey(computerId: ComputerId, folderId: string): string {
  const normalized = normalizeComputerId(computerId);
  return isRemoteComputerId(normalized) ? `folder:${normalized}:${folderId}` : folderId;
}

/**
 * Resolves a computer section or band's collapsed state without double-applying `foldAll`.
 * An explicit operator flag wins; otherwise `foldAll` wins; otherwise the section's default applies.
 */
export function resolveComputerSectionFold(options: {
  flag: boolean | undefined;
  foldAll: SessionFoldAll;
  defaultFolded: boolean;
  filtering?: boolean;
}): boolean {
  if (options.filtering) return false;
  if (options.flag !== undefined) return options.flag;
  if (options.foldAll === "collapsed") return true;
  if (options.foldAll === "groups" || options.foldAll === "expanded") return false;
  return options.defaultFolded;
}

/** True when a stored fold key belongs to a remote computer (evicted on sign-out/switch, C3). */
export function isRemoteFoldKey(key: string): boolean {
  const segment = key.includes("\u0000") ? key.slice(key.lastIndexOf("\u0000") + 1) : key;
  if (segment.startsWith("computer:")) {
    return isRemoteComputerId(segment.slice("computer:".length));
  }
  if (
    segment.startsWith("project:") ||
    segment.startsWith("profile:") ||
    segment.startsWith("folder:") ||
    segment.startsWith("board:")
  ) {
    const rest = segment.slice(segment.indexOf(":") + 1);
    const colon = rest.indexOf(":");
    if (colon > 0) return isRemoteComputerId(rest.slice(0, colon));
  }
  return false;
}

/** Drops fold flags that reference remote computers (or one specific removed computer). */
export function withoutRemoteFoldFlags(
  flags: Record<string, boolean>,
  targetComputerId?: ComputerId
): Record<string, boolean> {
  const entries = Object.entries(flags);
  const kept = entries.filter(([key]) => {
    if (targetComputerId !== undefined) {
      const target = normalizeComputerId(targetComputerId);
      const segment = key.includes("\u0000") ? key.slice(key.lastIndexOf("\u0000") + 1) : key;
      return !(
        segment === `computer:${target}` ||
        segment.startsWith(`project:${target}:`) ||
        segment.startsWith(`profile:${target}:`) ||
        segment.startsWith(`folder:${target}:`) ||
        segment.startsWith(`board:${target}:`)
      );
    }
    return !isRemoteFoldKey(key);
  });
  return kept.length === entries.length ? flags : Object.fromEntries(kept);
}

export function toggledFlag(
  flags: Record<string, boolean>,
  id: string,
  collapsedByDefault = false
): Record<string, boolean> {
  return { ...flags, [id]: !(flags[id] ?? collapsedByDefault) };
}

/** A stored flag wins; anything else follows the window's `foldAll`. */
export function sessionFoldSet(
  flags: Record<string, boolean>,
  foldAll: SessionFoldAll
): SessionFoldSet {
  return { has: id => flags[id] ?? foldAll === "collapsed" };
}

/** What a session row's branch reads: the stored folds under the window's `foldAll`. */
export function sessionThreadFolds(input: {
  collapsedThreadIds: readonly string[];
  openThreadIds: readonly string[];
  subagentThreadIds: readonly string[];
  foldAll: SessionFoldAll;
  /** A search shows what it matches: `foldAll` never hides a matching child. */
  filtering: boolean;
  /** The Archived shelf: threads start folded until the operator opens one. */
  archive?: boolean;
  /** A Filter facet narrows the list: context threads open on their matches. */
  contextOpen?: boolean;
  /** The row key of the session on screen, which a subagent fold never hides. */
  currentRowKey?: string;
}): { collapsedThreads: SessionThreadFoldSet; subagentThreads: SessionSubagentFolds } {
  const collapsed = new Set(input.collapsedThreadIds);
  const open = new Set(input.openThreadIds);
  const subagents = new Set(input.subagentThreadIds);
  const foldAll = input.filtering ? null : input.foldAll;
  // Expand groups folds child session lists like Collapse all; only Expand all opens subagents.
  // The archive folds them until a fold choice says otherwise.
  const foldsThreads =
    foldAll === "collapsed" ||
    foldAll === "groups" ||
    (foldAll === null && input.archive === true && !input.filtering);
  return {
    collapsedThreads: {
      has: id => collapsed.has(id) || (foldsThreads && !open.has(id)),
      hasFoldedByDefault: id => collapsed.has(id) || (!open.has(id) && foldAll !== "expanded"),
      filtering: input.filtering,
      ...(input.contextOpen ? { hasContext: (id: string) => collapsed.has(id) } : {}),
      ...(input.contextOpen ? { foldsSubagents: true } : {}),
      ...(input.currentRowKey ? { current: input.currentRowKey } : {}),
    },
    subagentThreads: {
      has: id => subagents.has(id),
      ...(foldAll === "expanded"
        ? { whenChildless: { has: (id: string) => !collapsed.has(id) && !open.has(id) } }
        : {}),
    },
  };
}

/** Subagent lists start closed, so only an open one is stored. */
export function withoutFalseFlag(
  flags: Record<string, boolean>,
  id: string,
  value: boolean
): Record<string, boolean> {
  if (value) return { ...flags, [id]: true };
  if (!Object.hasOwn(flags, id)) return flags;
  return Object.fromEntries(Object.entries(flags).filter(([key]) => key !== id));
}

/**
 * Group ids carry their whole lens, so every scope, profile, and grouping the
 * operator ever toggled would pile up if an expand kept a `false` flag. A group
 * back at its default just drops the entry: only exceptions to it are stored.
 */
export function toggledGroup(
  flags: Record<string, boolean>,
  id: string,
  collapsedByDefault = false
): Record<string, boolean> {
  const collapsed = !(flags[id] ?? collapsedByDefault);
  if (collapsed !== collapsedByDefault) return { ...flags, [id]: collapsed };
  return Object.fromEntries(Object.entries(flags).filter(([key]) => key !== id));
}

function oneOf<T extends string>(values: readonly T[], value: unknown): T | null {
  return values.find(candidate => candidate === value) ?? null;
}
