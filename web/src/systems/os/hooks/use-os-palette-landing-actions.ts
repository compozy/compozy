import { useLocale } from "@compozy/i18n/react";
import {
  sessionWindowInstanceKey,
  sessionWindowRouteComputer,
} from "../lib/session-window-identity";
import { matchSessionInstance } from "../lib/app-catalog";
import { isRemoteComputerId, normalizeComputerId } from "@/lib/computer-scope";
import { notifyUser } from "@/lib/user-feedback";
import {
  consumeChooseSessionTerminalQuote,
  requestSessionLinkDialog,
  requestSessionParentPicker,
  requestSessionMoveToComputer,
  requestSessionRewindPicker,
  requestSessionSameSetup,
  sessionRowKey,
} from "@/systems/session";
import {
  destinationCopy,
  ownerDataScope,
  sameDataScope,
  type DataScope,
  type WorkspacePayload,
} from "@/systems/workspace";

import { workspaceSwitchFeedback } from "../lib/cmd-palette-feedback";
import { boundRoute } from "../lib/open-target";
import type { OsAppId, OsWindowRoute } from "../lib/os-types";
import { windowManagerStore } from "../stores/window-manager-store";
import { useAttentionJump } from "./use-attention-jump";
import type {
  OsPaletteEntities,
  OsPaletteSessionResult,
  OsPaletteWorktreeResult,
} from "./use-os-palette-entities";
import { useOsShell } from "./use-os-shell";

interface UseOsPaletteLandingActionsOptions {
  close: () => void;
  /** The palette is choosing a destination: for a New Tab window, or for an empty desktop. */
  destination: boolean;
  /** The New Tab window the pick replaces; null on an empty desktop. */
  destinationWindowId: string | null;
  entities: OsPaletteEntities;
  registeredWorkspaces: readonly WorkspacePayload[];
  /** The menubar destination; a session elsewhere switches it, except under All projects. */
  dataScope: DataScope | null;
}

export function useOsPaletteLandingActions({
  close,
  destination,
  destinationWindowId,
  entities,
  registeredWorkspaces,
  dataScope,
}: UseOsPaletteLandingActionsOptions) {
  const locale = useLocale();

  const { manager, coordinator } = useOsShell();
  const jumpToSession = useAttentionJump();
  const pickDestination = (target: {
    app: OsAppId;
    instanceKey?: string;
    route?: OsWindowRoute;
  }) => {
    if (!destination) return;
    windowManagerStore.trigger.paletteIntentCleared();
    // An empty desktop has no tab to replace, and another client may have closed the New Tab
    // already (#1799): either way the pick opens unanchored, with nothing left to close.
    const destinationWindow =
      destinationWindowId === null ? undefined : manager.getState().windows[destinationWindowId];
    if (destinationWindowId === null || destinationWindow === undefined) {
      void coordinator.userOpen(target);
      return;
    }
    const replaceDestination = (openedId: string | null) => {
      if (openedId !== null) void manager.closeWindow(destinationWindowId);
    };
    if (destinationWindow.inSplit) {
      // A split pane (Split right/down): the pick opens tiled beside the focused New Tab and the
      // New Tab closes, so the pick takes its pane. A stack target would open a separate tab.
      void coordinator
        .userFocus(destinationWindowId)
        .then(() => coordinator.userOpen({ ...target, forceNewInstance: true, placement: "split" }))
        .then(replaceDestination);
      return;
    }
    void coordinator
      .userOpen({ ...target, afterWindowId: destinationWindowId })
      .then(replaceDestination);
  };
  const landSession = (session: OsPaletteSessionResult) => {
    if (session.busy) return;
    consumeChooseSessionTerminalQuote(
      sessionRowKey({
        sessionId: session.sessionId,
        computerId: normalizeComputerId(session.computerId),
      })
    );
    const binding = ownerDataScope(session.workspaceId);
    const remote = isRemoteComputerId(session.computerId);
    // Under All projects the session opens in place; only a focused destination switches.
    if (
      !remote &&
      dataScope !== null &&
      dataScope.kind !== "all" &&
      !sameDataScope(dataScope, binding)
    ) {
      const name =
        binding.kind === "user"
          ? destinationCopy(locale).user
          : (registeredWorkspaces.find(workspace => workspace.id === binding.workspaceId)?.name ??
            session.workspaceLabel ??
            binding.workspaceId);
      notifyUser(workspaceSwitchFeedback(name, session.title, locale));
    }
    jumpToSession({
      sessionId: session.sessionId,
      agentName: session.agentName,
      workspaceId: session.workspaceId,
      ...(remote ? { computerId: session.computerId } : {}),
      ...(session.find ? { find: session.find } : {}),
    });
  };

  return {
    destination,
    destinationWindowId,
    goToTab: (windowId: string) => {
      close();
      void coordinator.userActivateWindow(windowId);
    },
    landSession,
    openSession: (session: OsPaletteSessionResult) => {
      if (session.busy) return;
      if (destination) {
        consumeChooseSessionTerminalQuote(
          sessionRowKey({
            sessionId: session.sessionId,
            computerId: normalizeComputerId(session.computerId),
          })
        );
        close();
        pickDestination({
          app: "session",
          instanceKey: sessionWindowInstanceKey(
            session.sessionId,
            normalizeComputerId(session.computerId)
          ),

          // The All projects desktop binds the window to the session's own scope.
          route:
            dataScope?.kind === "all"
              ? boundRoute({ binding: ownerDataScope(session.workspaceId), route: session.route })
              : session.route,
        });
        return;
      }
      landSession(session);
      close();
    },
    linkSession: (sessionId: string) => {
      const state = manager.getState();
      const window = state.focusedId ? state.windows[state.focusedId] : undefined;
      const computerId = sessionWindowRouteComputer(window?.route);
      close();
      if (window && isRemoteComputerId(computerId)) {
        if (window.instanceKey !== sessionId) return;
        const id = matchSessionInstance(window.route.pathname);
        if (id) requestSessionLinkDialog(id, computerId);
        return;
      }
      requestSessionLinkDialog(sessionId);
    },
    moveSession: (sessionId: string) => {
      const state = manager.getState();
      const route = state.focusedId ? state.windows[state.focusedId]?.route : undefined;
      if (isRemoteComputerId(sessionWindowRouteComputer(route))) return;
      close();
      requestSessionParentPicker(sessionId);
    },
    newSessionSameSetup: (sessionId: string) => {
      close();
      requestSessionSameSetup(sessionId);
    },
    moveToComputer: (sessionId: string) => {
      close();
      requestSessionMoveToComputer(sessionId);
    },
    rewindSession: (sessionId: string) => {
      close();
      requestSessionRewindPicker(sessionId);
    },
    pickDestination,
    selectWorktree: (entry: OsPaletteWorktreeResult) => {
      close();
      entities.selectWorktree(entry);
    },
  };
}

export type OsPaletteLandingActions = ReturnType<typeof useOsPaletteLandingActions>;
