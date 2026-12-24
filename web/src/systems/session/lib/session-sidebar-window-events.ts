import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import { SHELL_WORKTREE_SCOPE } from "@/systems/workspace";

import { parseSessionRowKey } from "./session-row-ref";
import { withoutRemoteLabelViews } from "./session-labels-view-state";
import type { SessionSidebarContext } from "./session-sidebar-persistence";
import {
  DEFAULT_SCOPE_STATE,
  normalizedComputerScope,
  withoutRemoteFoldFlags,
  type SessionSidebarScopeState,
  type SessionWindowComputerScope,
} from "./session-sidebar-scope";

/**
 * A scope with no entry of its own follows the shell (last-used) state, so a
 * new window opens looking like the last one the operator touched. Its order,
 * grouping, computers layer and computer scope are the exception: read them
 * through `resolveSessionWindowOrder`.
 */
export function resolveSessionSidebarScope(
  byScope: Record<string, SessionSidebarScopeState>,
  scopeId: string
): SessionSidebarScopeState {
  return byScope[scopeId] ?? byScope[SHELL_WORKTREE_SCOPE] ?? DEFAULT_SCOPE_STATE;
}

/**
 * A window's own order, grouping, computers layer and computer scope. A window
 * never inherits them from the shell (last-used) state: until it chooses, order
 * and layer read `null` (daemon seed) and scope reads `"all"` (Q6).
 */
export function resolveSessionWindowOrder(
  byScope: Record<string, SessionSidebarScopeState>,
  scopeId: string
): Pick<SessionSidebarScopeState, "sort" | "groupBy" | "computers" | "alwaysOn" | "computerScope"> {
  const entry = byScope[scopeId];
  if (!entry) return NO_WINDOW_ORDER;
  return {
    sort: entry.sort,
    groupBy: entry.groupBy,
    computers: entry.computers,
    alwaysOn: entry.alwaysOn,
    computerScope: entry.computerScope,
  };
}

export const NO_WINDOW_ORDER = {
  sort: null,
  groupBy: null,
  computers: null,
  alwaysOn: null,
  computerScope: "all" as SessionWindowComputerScope,
  labelViews: {},
} as const;

/**
 * The state a gesture starts from: inherited rail state, never an inherited order, scope or open
 * always-on drawer (US-003: a drawer's open state belongs to its window).
 */
export function scopeBaseState(
  byScope: Record<string, SessionSidebarScopeState>,
  scopeId: string
): SessionSidebarScopeState {
  const state = resolveSessionSidebarScope(byScope, scopeId);
  return Object.hasOwn(byScope, scopeId) || scopeId === SHELL_WORKTREE_SCOPE
    ? state
    : { ...state, ...NO_WINDOW_ORDER, alwaysOnDrawers: DEFAULT_SCOPE_STATE.alwaysOnDrawers };
}

/**
 * Writes one scope and makes it the last-used state new windows inherit. The
 * board view, its filter, the order, grouping, computers layer and computer
 * scope stay with their window: a new window starts at All computers (Q6) and
 * the daemon's seed layer.
 */
export function withScopeState(
  context: SessionSidebarContext,
  scopeId: string,
  update: (state: SessionSidebarScopeState) => SessionSidebarScopeState
): SessionSidebarContext {
  const next = update(scopeBaseState(context.byScope, scopeId));
  const previousShell = context.byScope[SHELL_WORKTREE_SCOPE];
  const shell: SessionSidebarScopeState = {
    ...next,
    view: DEFAULT_SCOPE_STATE.view,
    hideChildren: DEFAULT_SCOPE_STATE.hideChildren,
    filters: DEFAULT_SCOPE_STATE.filters,
    collapsedBoardColumns: previousShell?.collapsedBoardColumns ?? {},
    sort: previousShell?.sort ?? null,
    groupBy: previousShell?.groupBy ?? null,
    computers: previousShell?.computers ?? null,
    // A new window follows the daemon's placement seed, never another window's choice.
    alwaysOn: previousShell?.alwaysOn ?? null,
    computerScope: DEFAULT_SCOPE_STATE.computerScope,
    // Label views stay per window and never leak through the shell entry.
    labelViews: {},
    // Only a drag sets the drawer width new windows start from (`drawerWidthChanged`).
    drawerWidth: previousShell?.drawerWidth ?? null,
    // Open always-on drawers stay with their window; a new window starts with them closed.
    alwaysOnDrawers: DEFAULT_SCOPE_STATE.alwaysOnDrawers,
  };
  return {
    ...context,
    byScope: { ...context.byScope, [SHELL_WORKTREE_SCOPE]: shell, [scopeId]: next },
  };
}

/**
 * Account sign-out or switch (C3, Rule 23): resets every window's computer scope
 * to `"all"` and removes every remote computer's fold flags. Local folds stay.
 */
function withoutComputerThreadFlags(flags: Record<string, boolean>, target?: ComputerId) {
  const entries = Object.entries(flags);
  const kept = entries.filter(([key]) => {
    const { computerId } = parseSessionRowKey(key);
    return target ? computerId !== target : !isRemoteComputerId(computerId);
  });
  return kept.length === entries.length ? flags : Object.fromEntries(kept);
}

export function evictRemoteSessionSidebarState(
  context: SessionSidebarContext
): SessionSidebarContext | undefined {
  let changed = false;
  const byScope: Record<string, SessionSidebarScopeState> = {};
  for (const [scopeId, state] of Object.entries(context.byScope)) {
    const nextComputerScope = isRemoteComputerId(state.computerScope)
      ? DEFAULT_SCOPE_STATE.computerScope
      : state.computerScope;
    const nextGroups = withoutRemoteFoldFlags(state.collapsedGroups);
    const nextDrawers = withoutRemoteFoldFlags(state.alwaysOnDrawers);
    const nextFolders = withoutRemoteFoldFlags(state.collapsedFolders);
    const nextThreads = withoutComputerThreadFlags(state.collapsedThreads);
    const nextSubagents = withoutComputerThreadFlags(state.subagentThreads);
    const nextLabelViews = withoutRemoteLabelViews(state.labelViews);
    if (
      nextComputerScope !== state.computerScope ||
      nextGroups !== state.collapsedGroups ||
      nextDrawers !== state.alwaysOnDrawers ||
      nextFolders !== state.collapsedFolders ||
      nextThreads !== state.collapsedThreads ||
      nextSubagents !== state.subagentThreads ||
      nextLabelViews !== state.labelViews
    ) {
      changed = true;
      byScope[scopeId] = {
        ...state,
        computerScope: nextComputerScope,
        collapsedGroups: nextGroups,
        alwaysOnDrawers: nextDrawers,
        collapsedFolders: nextFolders,
        collapsedThreads: nextThreads,
        subagentThreads: nextSubagents,
        labelViews: nextLabelViews,
      };
    } else {
      byScope[scopeId] = state;
    }
  }
  return changed ? { ...context, byScope } : undefined;
}

/**
 * Removed or disabled computer (C2, C4): resets any window scoped to that
 * computer back to `"all"` and drops its fold flags.
 */
export function clearRemovedComputerFromSidebarState(
  context: SessionSidebarContext,
  computerId: ComputerId
): SessionSidebarContext | undefined {
  const target = normalizedComputerScope(computerId);
  if (target === "all" || target === "local") return undefined;
  let changed = false;
  const byScope: Record<string, SessionSidebarScopeState> = {};
  for (const [scopeId, state] of Object.entries(context.byScope)) {
    const nextScope =
      state.computerScope === target ? DEFAULT_SCOPE_STATE.computerScope : state.computerScope;
    const nextGroups = withoutRemoteFoldFlags(state.collapsedGroups, target);
    const nextDrawers = withoutRemoteFoldFlags(state.alwaysOnDrawers, target);
    const nextFolders = withoutRemoteFoldFlags(state.collapsedFolders, target);
    const nextThreads = withoutComputerThreadFlags(state.collapsedThreads, target);
    const nextSubagents = withoutComputerThreadFlags(state.subagentThreads, target);
    const nextLabelViews = withoutRemoteLabelViews(state.labelViews, target);
    if (
      nextScope !== state.computerScope ||
      nextGroups !== state.collapsedGroups ||
      nextDrawers !== state.alwaysOnDrawers ||
      nextFolders !== state.collapsedFolders ||
      nextThreads !== state.collapsedThreads ||
      nextSubagents !== state.subagentThreads ||
      nextLabelViews !== state.labelViews
    ) {
      changed = true;
      byScope[scopeId] = {
        ...state,
        computerScope: nextScope,
        collapsedGroups: nextGroups,
        alwaysOnDrawers: nextDrawers,
        collapsedFolders: nextFolders,
        collapsedThreads: nextThreads,
        subagentThreads: nextSubagents,
        labelViews: nextLabelViews,
      };
    } else {
      byScope[scopeId] = state;
    }
  }
  return changed ? { ...context, byScope } : undefined;
}

/** Moves fold flags stored under a fallback lens to the lens it resolved to; existing wins. */
function withResolvedLensFlags(
  flags: Record<string, boolean>,
  from: string,
  to: string
): Record<string, boolean> {
  const prefix = `${from}\u0000`;
  const entries = Object.entries(flags).filter(([id]) => id.startsWith(prefix));
  if (entries.length === 0) return flags;
  const next = { ...flags };
  for (const [id, value] of entries) {
    next[`${to}\u0000${id.slice(prefix.length)}`] ??= value;
    delete next[id];
  }
  return next;
}

/**
 * A profile's group folds and open drawers stored under its name move to its id once the
 * profile list resolves it. Each window resolves independently, the shell entry included.
 */
export function withResolvedGroupLens(
  context: SessionSidebarContext,
  from: string,
  to: string
): SessionSidebarContext | undefined {
  if (from === to) return undefined;
  const byScope = { ...context.byScope };
  let changed = false;
  for (const [scopeId, state] of Object.entries(byScope)) {
    const collapsedGroups = withResolvedLensFlags(state.collapsedGroups, from, to);
    const alwaysOnDrawers = withResolvedLensFlags(state.alwaysOnDrawers, from, to);
    if (collapsedGroups === state.collapsedGroups && alwaysOnDrawers === state.alwaysOnDrawers) {
      continue;
    }
    byScope[scopeId] = { ...state, collapsedGroups, alwaysOnDrawers };
    changed = true;
  }
  return changed ? { ...context, byScope } : undefined;
}
