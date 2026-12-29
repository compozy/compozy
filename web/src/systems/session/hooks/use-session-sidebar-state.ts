import { useEffect } from "react";
import { createStoreLogic } from "@xstate/store";
import { persist, rehydrateStore } from "@xstate/store/persist";
import { useSelector } from "@xstate/store-react";

import { useWorktreeScopeId } from "@/hooks/use-window-scope";
import { onAccountScopeEvicted } from "@/lib/computer-scope";
import { SHELL_WORKTREE_SCOPE } from "@/systems/workspace";

import type {
  SessionListAlwaysOnPlacement,
  SessionListComputerLayout,
  SessionListGroupBy,
  SessionListSort,
} from "../lib/session-list-preferences";
import { sessionListShelfStore, type SessionListShelf } from "../lib/session-list-shelf";
import {
  closedSessionSidebarScopes,
  mergeSessionSidebarPreferences,
  migrateSessionSidebarPreferences,
  persistSessionSidebarPrune,
  prunedSessionSidebarScopes,
  type SessionSidebarContext,
} from "../lib/session-sidebar-persistence";
import {
  normalizedComputerScope,
  sessionFoldSet,
  toggledFlag,
  toggledGroup,
  withoutFalseFlag,
  type SessionFoldAll,
  type SessionFoldSet,
  type SessionSidebarScopeState,
  type SessionWindowComputerScope,
  type SessionWindowViewMode,
} from "../lib/session-sidebar-scope";
import { sessionWindowSearchStore } from "../lib/session-window-search";
import {
  clearRemovedComputerFromSidebarState,
  evictRemoteSessionSidebarState,
  resolveSessionSidebarScope,
  resolveSessionWindowOrder,
  scopeBaseState,
  withResolvedGroupLens,
  withScopeState,
} from "../lib/session-sidebar-window-events";
import type { SessionThreadSegment } from "../lib/session-thread-branch";
import {
  normalizedSessionListFilters,
  type SessionListFilterState,
} from "../lib/session-list-filter";
import {
  clearSessionSidebarLabelFolds,
  toggleSessionSidebarLabelFold,
  updateSessionSidebarLabelView,
} from "../lib/session-sidebar-label-events";
import type { SessionLabelViewState } from "../lib/session-labels-types";
import { normalizeSessionBoardDrawerWidth } from "../lib/session-board-drawer-width";
import {
  normalizeSessionSidebarWidth,
  SESSION_SIDEBAR_DEFAULT_WIDTH,
} from "../lib/session-sidebar-width";

export type {
  SessionFoldAll,
  SessionFoldSet,
  SessionSidebarScopeState,
  SessionWindowComputerScope,
  SessionWindowViewMode,
};
export { resolveSessionSidebarScope, resolveSessionWindowOrder };

export const SESSION_SIDEBAR_STORAGE_KEY = "compozy:session:sidebar:v1";

export const sessionSidebarLogic = createStoreLogic({
  context: (): SessionSidebarContext => ({ byScope: {}, partitionByScope: {} }),
  on: {
    sidebarToggled: (context, event: { scopeId: string }) =>
      withScopeState(context, event.scopeId, state => ({ ...state, open: !state.open })),
    sidebarVisibilityChanged: (context, event: { scopeId: string; open: boolean }) =>
      withScopeState(context, event.scopeId, state => ({ ...state, open: event.open })),
    threadBranchChanged: (
      context,
      event: { scopeId: string; sessionId: string; segment: SessionThreadSegment | null }
    ) => {
      if (!event.sessionId) {
        return;
      }
      return withScopeState(context, event.scopeId, state => ({
        ...state,
        collapsedThreads: {
          ...state.collapsedThreads,
          [event.sessionId]: event.segment !== "children",
        },
        subagentThreads: withoutFalseFlag(
          state.subagentThreads,
          event.sessionId,
          event.segment === "subagents"
        ),
      }));
    },
    viewChanged: (context, event: { scopeId: string; view: SessionWindowViewMode }) => {
      if (resolveSessionSidebarScope(context.byScope, event.scopeId).view === event.view) return;
      return withScopeState(context, event.scopeId, state => ({ ...state, view: event.view }));
    },
    hideChildrenChanged: (context, event: { scopeId: string; hideChildren: boolean }) => {
      // The shell entry seeds new windows, and this filter never seeds.
      if (event.scopeId === SHELL_WORKTREE_SCOPE) return;
      return withScopeState(context, event.scopeId, state => ({
        ...state,
        hideChildren: event.hideChildren,
      }));
    },
    /** The board's "Show automation runs": the list's Automation runs facet. */
    showAutomationChanged: (context, event: { scopeId: string; show: boolean }) => {
      // Like the board's filter, the Filter never seeds new windows.
      if (event.scopeId === SHELL_WORKTREE_SCOPE) return;
      return withScopeState(context, event.scopeId, state => ({
        ...state,
        filters: { ...state.filters, automation: event.show },
      }));
    },
    filtersChanged: (context, event: { scopeId: string; filters: SessionListFilterState }) => {
      if (event.scopeId === SHELL_WORKTREE_SCOPE) return;
      return withScopeState(context, event.scopeId, state => ({
        ...state,
        filters: normalizedSessionListFilters(event.filters, undefined, { keepEmpty: true }),
      }));
    },
    labelViewChanged: (
      context,
      event: { scopeId: string; viewKey: string; view: SessionLabelViewState }
    ) => updateSessionSidebarLabelView(context, event),
    labelFoldToggled: (
      context,
      event: { scopeId: string; viewKey: string; foldKey: string; defaultCollapsed?: boolean }
    ) => toggleSessionSidebarLabelFold(context, event),
    boardColumnCollapsedChanged: (
      context,
      event: { scopeId: string; columnId: string; collapsed: boolean }
    ) =>
      withScopeState(context, event.scopeId, state => ({
        ...state,
        collapsedBoardColumns: withoutFalseFlag(
          state.collapsedBoardColumns,
          event.columnId,
          event.collapsed
        ),
      })),
    sortChanged: (context, event: { scopeId: string; sort: SessionListSort }) =>
      withScopeState(context, event.scopeId, state => ({ ...state, sort: event.sort })),
    groupByChanged: (context, event: { scopeId: string; groupBy: SessionListGroupBy }) =>
      withScopeState(context, event.scopeId, state => ({ ...state, groupBy: event.groupBy })),
    computersChanged: (context, event: { scopeId: string; computers: SessionListComputerLayout }) =>
      withScopeState(context, event.scopeId, state => ({ ...state, computers: event.computers })),
    alwaysOnChanged: (
      context,
      event: { scopeId: string; alwaysOn: SessionListAlwaysOnPlacement }
    ) => withScopeState(context, event.scopeId, state => ({ ...state, alwaysOn: event.alwaysOn })),
    /** Only its own toggle moves a drawer (BR-6): fold-all gestures never write it. */
    alwaysOnDrawerToggled: (context, event: { scopeId: string; drawerId: string }) => {
      if (!event.drawerId) return;
      return withScopeState(context, event.scopeId, state => ({
        ...state,
        alwaysOnDrawers: withoutFalseFlag(
          state.alwaysOnDrawers,
          event.drawerId,
          state.alwaysOnDrawers[event.drawerId] !== true
        ),
      }));
    },
    computerScopeChanged: (
      context,
      event: { scopeId: string; computerScope: SessionWindowComputerScope }
    ) =>
      withScopeState(context, event.scopeId, state => ({
        ...state,
        computerScope: normalizedComputerScope(event.computerScope),
      })),
    remoteAccountEvicted: context => evictRemoteSessionSidebarState(context),
    remoteComputerRemoved: (context, event: { computerId: string }) =>
      clearRemovedComputerFromSidebarState(context, event.computerId),
    showEmptyProjectsChanged: (context, event: { scopeId: string; show: boolean }) =>
      withScopeState(context, event.scopeId, state => ({
        ...state,
        showEmptyProjects: event.show,
      })),
    /** Every fold follows the choice again: older exceptions end here. Board columns are apart. */
    foldAllChanged: (context, event: { scopeId: string; foldAll: Exclude<SessionFoldAll, null> }) =>
      withScopeState(context, event.scopeId, state => ({
        ...state,
        foldAll: event.foldAll,
        collapsedThreads: {},
        subagentThreads: {},
        collapsedFolders: {},
        collapsedGroups: {},
        labelViews: clearSessionSidebarLabelFolds(state.labelViews),
      })),
    widthChanged: (context, event: { scopeId: string; width: number }) => {
      const width = normalizeSessionSidebarWidth(event.width);
      if (width === null) {
        return;
      }
      if (resolveSessionSidebarScope(context.byScope, event.scopeId).width === width) {
        return;
      }
      return withScopeState(context, event.scopeId, state => ({ ...state, width }));
    },
    drawerWidthChanged: (context, event: { scopeId: string; width: number }) => {
      const drawerWidth = normalizeSessionBoardDrawerWidth(event.width);
      if (drawerWidth === null) return;
      const scopeWidth = resolveSessionSidebarScope(context.byScope, event.scopeId).drawerWidth;
      // A drag back to this window's own width still makes it the width new windows start from.
      const shellWidth = context.byScope[SHELL_WORKTREE_SCOPE]?.drawerWidth ?? null;
      if (scopeWidth === drawerWidth && shellWidth === drawerWidth) return;
      const next = withScopeState(context, event.scopeId, state => ({ ...state, drawerWidth }));
      // The width a new window starts from is the one last dragged, in any window.
      const shell = next.byScope[SHELL_WORKTREE_SCOPE];
      return {
        ...next,
        byScope: { ...next.byScope, [SHELL_WORKTREE_SCOPE]: { ...shell, drawerWidth } },
      };
    },
    widthReset: (context, event: { scopeId: string }) => {
      if (resolveSessionSidebarScope(context.byScope, event.scopeId).width === null) {
        return;
      }
      return withScopeState(context, event.scopeId, state => ({ ...state, width: null }));
    },
    folderToggled: (context, event: { scopeId: string; folderId: string }) => {
      if (!event.folderId) {
        return;
      }
      return withScopeState(context, event.scopeId, state => ({
        ...state,
        collapsedFolders: toggledFlag(
          state.collapsedFolders,
          event.folderId,
          state.foldAll === "collapsed"
        ),
      }));
    },
    groupToggled: (
      context,
      event: { scopeId: string; groupId: string; defaultCollapsed?: boolean }
    ) => {
      if (!event.groupId) {
        return;
      }
      return withScopeState(context, event.scopeId, state => ({
        ...state,
        collapsedGroups:
          event.defaultCollapsed !== undefined
            ? toggledFlag(
                state.collapsedGroups,
                event.groupId,
                state.foldAll === "collapsed"
                  ? true
                  : state.foldAll === "groups" || state.foldAll === "expanded"
                    ? false
                    : event.defaultCollapsed
              )
            : toggledGroup(state.collapsedGroups, event.groupId, state.foldAll === "collapsed"),
      }));
    },
    groupLensResolved: (context, event: { from: string; to: string }) =>
      withResolvedGroupLens(context, event.from, event.to),
    /**
     * Pins a window to the state it opened with. Without its own entry a window
     * would keep following the shell, i.e. every other window's gestures.
     */
    scopeSeeded: (context, event: { scopeId: string }) => {
      if (Object.hasOwn(context.byScope, event.scopeId)) {
        return;
      }
      return {
        ...context,
        byScope: {
          ...context.byScope,
          [event.scopeId]: scopeBaseState(context.byScope, event.scopeId),
        },
      };
    },
    /**
     * Windows close from any client, so no single owner can release a scope
     * deterministically — the shell prunes against the live window set instead.
     */
    scopesPruned: (context, event: { partition: string; liveScopeIds: readonly string[] }) =>
      prunedSessionSidebarScopes(context, event.partition, event.liveScopeIds),
    /** Clears in-memory rail state without touching persisted storage (for reload rehydration). */
    stateReset: (): SessionSidebarContext => ({ byScope: {}, partitionByScope: {} }),
  },
});

const SESSION_SIDEBAR_SCHEMA_VERSION = 3;

export const sessionSidebarStore = sessionSidebarLogic.createStore().with(
  persist({
    name: SESSION_SIDEBAR_STORAGE_KEY,
    version: SESSION_SIDEBAR_SCHEMA_VERSION,
    // Window cleanup is derived from the daemon, not an operator gesture.
    // Persisting it would let a background document overwrite another tab's choice.
    filter: event => event.type !== "scopesPruned" && event.type !== "stateReset",
    migrate: migrateSessionSidebarPreferences,
    merge: mergeSessionSidebarPreferences,
  })
);

onAccountScopeEvicted(() => {
  sessionSidebarStore.trigger.remoteAccountEvicted();
});

/**
 * Drops rail state for closed windows of one window-manager partition (the
 * workspace + profile whose snapshot lists `liveScopeIds`); other partitions'
 * windows and the shell entry stay.
 */
export function pruneSessionSidebarScopes(
  partition: string,
  liveScopeIds: readonly string[]
): void {
  const closed = closedSessionSidebarScopes(
    sessionSidebarStore.getSnapshot().context.partitionByScope,
    partition,
    liveScopeIds
  );
  sessionSidebarStore.trigger.scopesPruned({ partition, liveScopeIds });
  // A closed window's shelf and search text go with its rail entry.
  if (closed.length > 0) {
    sessionListShelfStore.trigger.scopesReleased({ scopeIds: closed });
    sessionWindowSearchStore.trigger.scopesReleased({ scopeIds: closed });
  }
  persistSessionSidebarPrune(
    { key: SESSION_SIDEBAR_STORAGE_KEY, version: SESSION_SIDEBAR_SCHEMA_VERSION },
    partition,
    liveScopeIds
  );
}

if (typeof window !== "undefined") {
  window.addEventListener("storage", event => {
    if (event.key === SESSION_SIDEBAR_STORAGE_KEY) {
      void rehydrateStore(sessionSidebarStore);
    }
  });
}

export interface UseSessionSidebarStateResult {
  open: boolean;
  toggle: () => void;
  setOpen: (open: boolean) => void;
  collapsedThreadIds: string[];
  /** Threads opened one by one, which stay open under Collapse all. */
  openThreadIds: string[];
  /** Parent sessions whose subagent list is open. */
  subagentThreadIds: string[];
  /** Shows one list under a session row, or folds its branch (`null`). */
  setThreadBranch: (sessionId: string, segment: SessionThreadSegment | null) => void;
  collapsedFolderIds: string[];
  /** Which folders are folded, `foldAll` included. */
  folderFolds: SessionFoldSet;
  toggleFolder: (folderId: string) => void;
  collapsedGroupIds: string[];
  /** Which groups are folded, `foldAll` included. */
  groupFolds: SessionFoldSet;
  /** A group's stored fold alone; `undefined` follows `foldAll`. */
  groupFlag: (groupId: string) => boolean | undefined;
  toggleGroup: (groupId: string, defaultCollapsed?: boolean) => void;
  /** Whether an always-on drawer is open; drawers start closed. */
  drawerOpen: (drawerId: string) => boolean;
  toggleDrawer: (drawerId: string) => void;
  /** The last Collapse all, Expand groups or Expand all in this window. */
  foldAll: SessionFoldAll;
  setFoldAll: (foldAll: Exclude<SessionFoldAll, null>) => void;
  /** Project grouping lists projects with no sessions too (#1085); new windows inherit it. */
  showEmptyProjects: boolean;
  setShowEmptyProjects: (show: boolean) => void;
  /** The list's Filter; per window, never inherited. */
  filters: SessionListFilterState;
  setFilters: (filters: SessionListFilterState) => void;
  /** The Filter's Automation runs facet, as the board's "Show automation runs" sets it (#1355). */
  showAutomation: boolean;
  setShowAutomation: (show: boolean) => void;
  /** The list's shelf (active, archive, or Later); per window, kept across selections, never persisted. */
  shelf: SessionListShelf;
  setShelf: (shelf: SessionListShelf) => void;
  /** Rail width in pixels: the operator's choice in this window, else the default. */
  width: number;
  setWidth: (width: number) => void;
  resetWidth: () => void;
}

/**
 * Sessions-rail state for the window scope rendering this hook: the window
 * itself inside an OS window, the focused window in shell chrome (so ⌘B, the
 * palette toggle, and session cycling act on what the operator is looking at),
 * and the shell scope outside the desktop.
 */
export function useSessionSidebarState(): UseSessionSidebarStateResult {
  const scopeId = useWorktreeScopeId();
  const seeded = useSelector(sessionSidebarStore, snapshot =>
    Object.hasOwn(snapshot.context.byScope, scopeId)
  );
  const state = useSelector(sessionSidebarStore, snapshot =>
    resolveSessionSidebarScope(snapshot.context.byScope, scopeId)
  );
  const shelf = useSelector(
    sessionListShelfStore,
    snapshot => snapshot.context.byScope[scopeId] ?? "active"
  );

  useEffect(() => {
    if (!seeded && scopeId !== SHELL_WORKTREE_SCOPE) {
      sessionSidebarStore.trigger.scopeSeeded({ scopeId });
    }
  }, [scopeId, seeded]);

  return {
    open: state.open,
    toggle: () => sessionSidebarStore.trigger.sidebarToggled({ scopeId }),
    setOpen: (nextOpen: boolean) =>
      sessionSidebarStore.trigger.sidebarVisibilityChanged({ scopeId, open: nextOpen }),
    collapsedThreadIds: flaggedIds(state.collapsedThreads),
    openThreadIds: Object.keys(state.collapsedThreads).filter(id => !state.collapsedThreads[id]),
    subagentThreadIds: flaggedIds(state.subagentThreads),
    setThreadBranch: (sessionId: string, segment: SessionThreadSegment | null) =>
      sessionSidebarStore.trigger.threadBranchChanged({ scopeId, sessionId, segment }),
    collapsedFolderIds: flaggedIds(state.collapsedFolders),
    folderFolds: sessionFoldSet(state.collapsedFolders, state.foldAll),
    toggleFolder: (folderId: string) =>
      sessionSidebarStore.trigger.folderToggled({ scopeId, folderId }),
    collapsedGroupIds: flaggedIds(state.collapsedGroups),
    groupFolds: sessionFoldSet(state.collapsedGroups, state.foldAll),
    groupFlag: groupId => state.collapsedGroups[groupId],
    toggleGroup: (groupId: string, defaultCollapsed?: boolean) =>
      sessionSidebarStore.trigger.groupToggled({ scopeId, groupId, defaultCollapsed }),
    drawerOpen: drawerId => state.alwaysOnDrawers[drawerId] === true,
    toggleDrawer: drawerId =>
      sessionSidebarStore.trigger.alwaysOnDrawerToggled({ scopeId, drawerId }),
    foldAll: state.foldAll,
    setFoldAll: foldAll => sessionSidebarStore.trigger.foldAllChanged({ scopeId, foldAll }),
    showEmptyProjects: state.showEmptyProjects,
    setShowEmptyProjects: (show: boolean) =>
      sessionSidebarStore.trigger.showEmptyProjectsChanged({ scopeId, show }),
    filters: state.filters,
    setFilters: (filters: SessionListFilterState) =>
      sessionSidebarStore.trigger.filtersChanged({ scopeId, filters }),
    showAutomation: state.filters.automation,
    setShowAutomation: (show: boolean) =>
      sessionSidebarStore.trigger.showAutomationChanged({ scopeId, show }),
    shelf,
    setShelf: (nextShelf: SessionListShelf) =>
      sessionListShelfStore.trigger.shelfChanged({ scopeId, shelf: nextShelf }),
    width: state.width ?? SESSION_SIDEBAR_DEFAULT_WIDTH,
    setWidth: (nextWidth: number) =>
      sessionSidebarStore.trigger.widthChanged({ scopeId, width: nextWidth }),
    resetWidth: () => sessionSidebarStore.trigger.widthReset({ scopeId }),
  };
}

function flaggedIds(flags: Record<string, boolean>): string[] {
  return Object.entries(flags).flatMap(([id, collapsed]) => (collapsed ? [id] : []));
}
