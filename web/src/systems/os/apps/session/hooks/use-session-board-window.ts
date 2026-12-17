import { useQueryClient } from "@tanstack/react-query";
import { useRef } from "react";

import { isRemoteComputerId, normalizeComputerId } from "@/lib/computer-scope";
import { notifyUser } from "@/lib/user-feedback";
import {
  SESSION_BOARD_DRAWER_SEARCH_KEY,
  sessionDetailOptions,
  setSessionWindowView,
  useSessionCreateActions,
  useSessionLabelViewState,
  useSessionsBoard,
  useSessionSidebarState,
  useSessionWindowOrder,
  useSessionWindowViewState,
  type SessionBoardPayload,
  type SessionLabelRef,
  type SessionLabelSourcesModel,
  type SessionLabelViewState,
  type SessionListGroupBy,
  type SessionWindowViewMode,
} from "@/systems/session";
import { isBoardSingleLabelGroup } from "@/systems/session/lib/session-board-label-status";
import { useProfileReadScope } from "@/systems/profiles";
import { ownerDataScope, useDataScope, workspaceSelectorForScope } from "@/systems/workspace";

import { useOsShell } from "../../../hooks/use-os-shell";
import { useSessionListLifecycleActions } from "../../../hooks/use-session-list-lifecycle-actions";
import {
  sessionWindowInstanceKey,
  sessionWindowRouteComputer,
} from "../../../lib/session-window-identity";
import { mruWindowInstance } from "../../../lib/window-instance-lookup";

import {
  useSessionWindowOpenSession,
  type SessionWindowSidebarTarget,
} from "../use-session-window-open-session";
import { useSessionBoardDrawer } from "./use-session-board-drawer";

const EMPTY_LABEL_SOURCES: SessionLabelSourcesModel = {
  sources: [],
  facets: [],
  bySourceKey: new Map(),
  isLoading: false,
  hasAnySupportedSource: false,
  allUnsupported: false,
  confirmedGroupInvalidation: () => ({ invalid: false }),
};

/**
 * Board reads plus the card gestures: a card opens its session in this window's drawer
 * (#1052) — or focuses the window that already shows it, in List — and the card menus run
 * the session list's lifecycle verbs. The View options are this window's, shared with its List.
 */
export function useSessionBoardWindow(
  windowId: string,
  sessionId: string | null,
  drawerOpen: boolean
) {
  const scope = useDataScope();
  const profile = useProfileReadScope();
  const { coordinator, manager } = useOsShell();
  const view = useSessionWindowViewState();
  const order = useSessionWindowOrder();
  const sidebar = useSessionSidebarState();
  const labelState = useSessionLabelViewState(order.computerScope, profile.key);
  const board = useSessionsBoard({
    scope,
    hideChildren: view.hideChildren,
    sort: order.sort,
    groupBy: order.groupBy,
    showEmptyProjects: sidebar.showEmptyProjects,
    showAutomation: sidebar.showAutomation,
    labelView: labelState.view,
  });
  const effectiveLabelSources = board.labelSources ?? EMPTY_LABEL_SOURCES;
  const activeLabelGroupBy =
    labelState.view.columnGroup === null &&
    isBoardSingleLabelGroup(labelState.view.groupBy, effectiveLabelSources)
      ? labelState.view.groupBy
      : null;
  const effectiveLabelView: SessionLabelViewState =
    labelState.view.columnGroup === null &&
    labelState.view.groupBy !== null &&
    activeLabelGroupBy === null
      ? { ...labelState.view, groupBy: null }
      : labelState.view;

  /** Selects a Single-select label group for Status swimlanes without changing List's conventional grouping. */
  const setLabelGroupBy = (groupBy: SessionLabelRef | null) => {
    if (groupBy !== null && !isBoardSingleLabelGroup(groupBy, effectiveLabelSources)) return;
    labelState.setView({ ...labelState.view, groupBy });
  };
  /** Selects a conventional Status grouping (`None`/`Project`/`Profile`), clearing any active label swimlane. */
  const setGroupBy = (next: SessionListGroupBy) => {
    if (labelState.view.groupBy !== null) {
      labelState.setView({ ...labelState.view, groupBy: null });
    }
    order.setGroupBy(next);
  };
  /** Switches Kanban Columns between Status (`null`) and a Single label group without altering List or Status grouping. */
  const setLabelColumnGroup = (columnGroup: SessionLabelRef | null) => {
    if (columnGroup !== null && !isBoardSingleLabelGroup(columnGroup, effectiveLabelSources)) {
      return;
    }
    labelState.setView({ ...labelState.view, columnGroup });
  };
  const { openForAgent } = useSessionCreateActions();
  const openSession = useSessionWindowOpenSession({ windowId, sessionId: sessionId ?? undefined });

  const openInDrawer = (target: SessionWindowSidebarTarget) => {
    const state = manager.getState();
    const computerId = normalizeComputerId(target.computerId);
    const matchingWindows = Object.fromEntries(
      Object.entries(state.windows).filter(
        ([, win]) => sessionWindowRouteComputer(win.route) === computerId
      )
    );
    const focusOrder = state.client?.focusOrder ?? [];
    const owner =
      mruWindowInstance(matchingWindows, focusOrder, {
        app: "session",
        instanceKey: sessionWindowInstanceKey(target.sessionId, computerId),
      }) ??
      mruWindowInstance(matchingWindows, focusOrder, {
        app: "session",
        instanceKey: target.sessionId,
      });
    // One window per session: a session another window shows is focused there, in List.
    if (owner && owner.id !== windowId) {
      setSessionWindowView(owner.id, "list");
      if (isRemoteComputerId(computerId)) {
        const search = { ...owner.route.search };
        delete search[SESSION_BOARD_DRAWER_SEARCH_KEY];
        void coordinator
          .userRetarget(owner.id, {
            app: "session",
            instanceKey: sessionWindowInstanceKey(target.sessionId, computerId),
            route: { ...owner.route, search },
          })
          .then(applied => {
            if (applied) void coordinator.userActivateWindow(owner.id);
          });
      } else {
        openSession(target, { newWindow: false, drawer: false });
      }
      return;
    }
    openSession(target, { newWindow: false, drawer: true });
  };
  const drawer = useSessionBoardDrawer({
    windowId,
    sessionId,
    open: drawerOpen,
    openSession: openInDrawer,
  });
  const lifecycle = useSessionListLifecycleActions({ onRemoved: drawer.onSessionRemoved });
  const actions = drawer.withLanding(lifecycle.actions);

  const queryClient = useQueryClient();
  // The latest open wins: a slower child lookup never replaces a later choice.
  const openRequest = useRef(0);
  const onOpen = (session: SessionBoardPayload) => {
    const request = ++openRequest.current;
    const workspaceId = session.workspace_id ?? "";
    const computerId = session.computerId;
    const open = (agentName: string) =>
      openInDrawer({ sessionId: session.id, agentName, workspaceId, computerId });
    if (session.agent_name.trim()) {
      open(session.agent_name);
      return;
    }
    // A rolled-up linked-work item names only its child session: read the child's agent so it
    // still opens in this drawer rather than in another window.
    const selector = workspaceSelectorForScope(ownerDataScope(workspaceId));
    void queryClient
      .ensureQueryData(sessionDetailOptions(selector, session.id, computerId))
      .then(child => {
        if (request === openRequest.current) open(child.agent_name);
      })
      .catch(() => {
        if (request !== openRequest.current) return;
        notifyUser({ message: "Couldn't open this session. Try again.", tone: "error" });
      });
  };
  /** List shows the drawer's session full size: leaving the board takes the drawer with it. */
  const setView = (next: SessionWindowViewMode) => {
    if (next === "list" && drawerOpen) drawer.close();
    view.setView(next);
  };

  return {
    view,
    setView,
    order,
    sidebar,
    profile,
    labelState,
    labelSources: effectiveLabelSources,
    activeLabelGroupBy,
    effectiveLabelView,
    setLabelGroupBy,
    setGroupBy,
    setLabelColumnGroup,
    board,
    lifecycle,
    actions,
    openForAgent,
    onOpen,
    openInDrawer,
    drawer,
  };
}
