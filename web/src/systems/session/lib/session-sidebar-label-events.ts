import { SHELL_WORKTREE_SCOPE } from "@/systems/workspace";

import type { SessionLabelViewState } from "./session-labels-types";
import {
  DEFAULT_SESSION_LABEL_VIEW_STATE,
  isSessionLabelViewEmpty,
  normalizeSessionLabelViewState,
} from "./session-labels-view-state";
import type { SessionSidebarContext } from "./session-sidebar-persistence";
import { toggledFlag } from "./session-sidebar-scope";
import { withScopeState } from "./session-sidebar-window-events";

/** Updates one window's per-`(computerScope, profileLens)` label view state. */
export function updateSessionSidebarLabelView(
  context: SessionSidebarContext,
  event: { scopeId: string; viewKey: string; view: SessionLabelViewState }
): SessionSidebarContext | undefined {
  if (event.scopeId === SHELL_WORKTREE_SCOPE || !event.viewKey.trim()) return;
  const normalized = normalizeSessionLabelViewState(event.view);
  return withScopeState(context, event.scopeId, state => {
    const nextViews = { ...state.labelViews };
    if (isSessionLabelViewEmpty(normalized)) {
      delete nextViews[event.viewKey];
    } else {
      nextViews[event.viewKey] = normalized;
    }
    return { ...state, labelViews: nextViews };
  });
}

/** Toggles one label group/column fold exception inside a window's label view state. */
export function toggleSessionSidebarLabelFold(
  context: SessionSidebarContext,
  event: { scopeId: string; viewKey: string; foldKey: string; defaultCollapsed?: boolean }
): SessionSidebarContext | undefined {
  if (event.scopeId === SHELL_WORKTREE_SCOPE || !event.viewKey.trim() || !event.foldKey.trim()) {
    return;
  }
  return withScopeState(context, event.scopeId, state => {
    const existing = state.labelViews[event.viewKey] ?? DEFAULT_SESSION_LABEL_VIEW_STATE;
    const nextFolds = toggledFlag(
      existing.folds,
      event.foldKey,
      event.defaultCollapsed ?? state.foldAll === "collapsed"
    );
    const updated: SessionLabelViewState = { ...existing, folds: nextFolds };
    return {
      ...state,
      labelViews: { ...state.labelViews, [event.viewKey]: updated },
    };
  });
}

/** Group commands reset list sections and board lanes. Board columns fold independently. */
export function clearSessionSidebarLabelFolds(
  labelViews: Readonly<Record<string, SessionLabelViewState>>
): Record<string, SessionLabelViewState> {
  const clearedLabelViews: Record<string, SessionLabelViewState> = {};
  for (const [key, entry] of Object.entries(labelViews)) {
    const folds = Object.fromEntries(
      Object.entries(entry.folds).filter(([key]) => key.startsWith("board-column:"))
    );
    const cleared: SessionLabelViewState = { ...entry, folds };
    if (!isSessionLabelViewEmpty(cleared)) clearedLabelViews[key] = cleared;
  }
  return clearedLabelViews;
}
