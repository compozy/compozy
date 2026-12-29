import { sessionRowKeyFor } from "@/systems/session/lib/session-row-ref";
import {
  useSessionCreateActions,
  useSessionLabelViewState,
  useSessionsBoard,
  useSessionSidebarState,
  useSessionWindowFilters,
  useSessionWindowOrder,
  useSessionWindowViewState,
  type SessionBoardPayload,
  type SessionLabelSourcesModel,
  type SessionWindowViewMode,
} from "@/systems/session";
import { useProfileReadScope } from "@/systems/profiles";
import { useDataScope } from "@/systems/workspace";

import { useSessionListLifecycleActions } from "../../../hooks/use-session-list-lifecycle-actions";
import { useOpenSessionInDrawer } from "./use-open-session-in-drawer";
import { useSessionAgentLookup } from "./use-session-agent-lookup";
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
  const view = useSessionWindowViewState();
  const order = useSessionWindowOrder();
  const sidebar = useSessionSidebarState();
  const labelState = useSessionLabelViewState(order.computerScope, profile.key);
  const windowFilters = useSessionWindowFilters();
  const board = useSessionsBoard({
    scope,
    hideChildren: view.hideChildren,
    sort: order.sort,
    groupBy: order.groupBy,
    showEmptyProjects: sidebar.showEmptyProjects,
    showAutomation: sidebar.showAutomation,
    labelView: labelState.view,
    filterParams: windowFilters.params,
  });
  const effectiveLabelSources = board.labelSources ?? EMPTY_LABEL_SOURCES;
  const { openForAgent } = useSessionCreateActions();
  const openInDrawer = useOpenSessionInDrawer(windowId, sessionId);
  const drawer = useSessionBoardDrawer({
    windowId,
    sessionId,
    open: drawerOpen,
    openSession: openInDrawer,
  });
  const lifecycle = useSessionListLifecycleActions({ onRemoved: drawer.onSessionRemoved });
  const actions = drawer.withLanding(lifecycle.actions);

  const withAgent = useSessionAgentLookup();
  const onOpen = (session: SessionBoardPayload) =>
    withAgent(session, agentName =>
      drawer.openCard(
        {
          sessionId: session.id,
          agentName,
          workspaceId: session.workspace_id ?? "",
          computerId: session.computerId,
        },
        sessionRowKeyFor(session)
      )
    );
  /** List shows the drawer's session full size, so it closes the drawer. The map keeps it. */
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
    windowFilters,
    board,
    lifecycle,
    actions,
    openForAgent,
    onOpen,
    openInDrawer,
    drawer,
  };
}
