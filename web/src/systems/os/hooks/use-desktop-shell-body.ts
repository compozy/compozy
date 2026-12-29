import * as m from "@compozy/i18n/messages/shell_commands";
import { useLocale } from "@compozy/i18n/react";
import { useEffect, useEffectEvent, useRef, type RefObject } from "react";
import { shallowEqual } from "@xstate/store";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { settingsGeneralOptions } from "@/systems/settings";

import { notifyUser } from "@/lib/user-feedback";

import { adjacentShortcutItem } from "../lib/adjacent-shortcut-item";
import { cycleSessionBoardDrawer } from "../lib/session-board-drawer-cycle";
import {
  sessionListVisibleOrder,
  sessionRowKey,
  sessionThreadFolds,
  useWorkspaceWorkingSessions,
  walkSessionList,
  withoutSessionComposerFocus,
  type SessionPayload,
} from "@/systems/session";
import { useSwitchProfile } from "@/systems/profiles";
import { useWorktreeListings } from "@/systems/workspace";

import { filesRouteProject } from "../lib/files-open-target";
import {
  sessionIdOfWindowInstanceKey,
  sessionWindowRouteComputer,
} from "../lib/session-window-identity";
import { desktopShellBridge, type DesktopShellEventMap } from "../lib/desktop-shell-bridge";
import type { OsAttentionSections, OsSessionAttentionRow } from "../lib/attention-model";
import type { PresentAttentionToast } from "../lib/attention-toast-request";
import type { PaletteShellHandlers } from "../lib/cmd-palette-client-ops";
import type { ClientCommandChannel } from "../lib/client-command-channel";
import type { OsDesktopRuntimeStore, OsOpenTarget, OsSplitEdge } from "../lib/os-types";
import { hasOpenDialog, openShellDialog } from "../lib/shell-dialog";
import { shortcutActionLabel } from "../lib/window-manager-shortcuts";
import type { WindowManagerRegisteredClientView } from "../lib/window-manager-types";
import { windowManagerStore } from "../stores/window-manager-store";
import type { DesktopOverviewSegmentRequest } from "../stores/window-manager-store-types";
import type { FocusedSessionControls } from "../components/focused-session-controls";
import { useDesktop } from "./use-desktop";
import { useDesktopOverlays, type DesktopOverlay } from "./use-desktop-overlays";
import { useDesktopPager, useDesktopShellState } from "./use-desktop-shell-state";
import type { DesktopShellModel } from "./use-desktop-shell-model";
import { useDesktopTransitionIntent } from "./use-window-manager-store";
import { useAttentionNotifier } from "./use-attention-notifier";
import { useAttentionJump } from "./use-attention-jump";
import { useCmdPaletteDispatch } from "./use-cmd-palette-dispatch";
import { useDocumentTitleBadge } from "./use-document-title-badge";
import { useFocusedSessionId, useFocusedTerminalId } from "./use-focused-session-id";
import { useOsAttention } from "./use-os-attention";
import { openPaletteView } from "./use-os-palette-view-stack";
import { subscribePaletteCommands } from "../lib/raise-palette-command";
import { subscribePaletteViewRaise } from "../lib/raise-palette-view";
import type { PaletteViewId } from "../lib/palette-view-registry";
import { useOsDocumentReducedMotion } from "./use-os-reduced-motion";
import { useOpenFilesApp } from "./use-open-files-app";
import { useOsShell } from "./use-os-shell";
import { useOsShortcuts } from "./use-os-shortcuts";
import { useReopenClosed } from "./use-reopen-closed";
import { usePaletteRegistry } from "./use-palette-registry";

/** The commands that toggle an overlay or that the overlay shows. They run while it is open. */
const OVERLAY_COMMAND_IDS: Partial<Record<DesktopOverlay, readonly string[]>> = {
  sessions: ["shell.sessions.toggle"],
  workspaces: ["workspace.picker", "scope.global.toggle"],
};

function subscribeDesktopSummon(
  listener: (payload: DesktopShellEventMap["shell:summon"]) => void
): (() => void) | undefined {
  const bridge = desktopShellBridge();
  return bridge?.on("shell:summon", listener);
}

export interface DesktopShellBodyOptions {
  /** First-run setup owns the shell; the chrome is inert and shortcuts are off. */
  firstRun?: boolean;
  onNewSession: () => void;
  /**
   * The focused window's sessions list and rail (`FocusedSessionControlsHost`), read when a
   * gesture runs: kept per window, they are never the body's to render.
   */
  sessionControls: RefObject<FocusedSessionControls | null>;
  /** The daemon's client-command channel reads the current shell seam through this port. */
  clientCommandChannel: ClientCommandChannel;
  /** The attached shell identity the palette invoke header must prove. */
  client: WindowManagerRegisteredClientView | null;
  /** The components layer's attention toast entry; the notifier hands it plain toast requests. */
  presentAttentionToast: PresentAttentionToast;
}

/** Threads the live registered client into the one dispatch invoke. */
export function paletteInvokeIdentity(
  client: Pick<WindowManagerRegisteredClientView, "clientId" | "attachmentToken"> | null
): { clientId?: string; attachmentToken?: string } {
  const clientId = client?.clientId.trim() ?? "";
  const attachmentToken = client?.attachmentToken.trim() ?? "";
  return {
    ...(clientId === "" ? {} : { clientId }),
    ...(attachmentToken === "" ? {} : { attachmentToken }),
  };
}

/**
 * Palette `window.tab.new`: dismiss the command surface, open the tab right after
 * the focused window's tab, then publish the returned window as the destination picker.
 */
export async function completePaletteNewTabOpen(options: {
  closePalette: () => void;
  afterWindowId: string | null;
  userOpen: (target: OsOpenTarget) => Promise<string | null>;
}): Promise<void> {
  options.closePalette();
  const windowId = await options.userOpen({
    app: "new-tab",
    ...(options.afterWindowId ? { afterWindowId: options.afterWindowId } : {}),
  });
  if (windowId !== null) {
    windowManagerStore.trigger.paletteIntentRequested({
      intent: { kind: "destination", windowId },
    });
  }
}

/**
 * Splits the focused window with a fresh New tab pane, then hands the palette its destination.
 *
 * Always a new instance, so an existing New tab or a pending open is never reused and two
 * quick splits make two panes; the daemon places it on `splitEdge` of the focused window.
 */
export async function completePaletteSplitOpen(options: {
  closePalette: () => void;
  splitEdge: OsSplitEdge;
  userOpen: (target: OsOpenTarget) => Promise<string | null>;
}): Promise<void> {
  options.closePalette();
  const windowId = await options.userOpen({
    app: "new-tab",
    forceNewInstance: true,
    placement: "split",
    splitEdge: options.splitEdge,
  });
  if (windowId !== null) {
    windowManagerStore.trigger.paletteIntentRequested({
      intent: { kind: "destination", windowId },
    });
  }
}

function completeDesktopTransition(): void {
  windowManagerStore.trigger.transitionIntentChanged({ intent: null });
}

function setDesktopManagerOpen(open: boolean): void {
  if (open) {
    windowManagerStore.trigger.overlayOpened({ overlay: { kind: "desktops-overview" } });
    return;
  }
  windowManagerStore.trigger.overlayClosed();
}

function openDesktopOverview(request: DesktopOverviewSegmentRequest): void {
  windowManagerStore.trigger.overviewSegmentRequested({ request });
}

export function shortcutAttentionTarget(
  sections: OsAttentionSections
): OsSessionAttentionRow | null {
  for (const row of [...sections.needsYou, ...sections.finished]) {
    if (row.kind === "session") return row;
  }
  return null;
}

function focusedSessionId(state: OsDesktopRuntimeStore) {
  const focusedId = state.focusedId;
  if (focusedId === null) return null;
  const window = state.windows[focusedId];
  return window?.app === "session" ? window.instanceKey : null;
}

/** The focused session window as the list keys its row: a remote window's key names its computer. */
export function focusedSessionRowKey(state: OsDesktopRuntimeStore): string | undefined {
  const focusedId = state.focusedId;
  const window = focusedId === null ? undefined : state.windows[focusedId];
  if (window?.app !== "session") return undefined;
  const computerId = sessionWindowRouteComputer(window.route);
  const sessionId = sessionIdOfWindowInstanceKey(window.instanceKey, computerId);
  return sessionId === null ? undefined : sessionRowKey({ computerId, sessionId });
}

/** Composes the live runtime models consumed by the presentational desktop shell body. */
export function useDesktopShellBody(model: DesktopShellModel, options: DesktopShellBodyOptions) {
  const locale = useLocale();
  const firstRun = options.firstRun ?? false;
  const desktopRef = useRef<HTMLDivElement>(null);
  const queryClient = useQueryClient();
  const desktop = useDesktopShellState();
  const overlays = useDesktopOverlays();
  const switcherOpen =
    overlays.activeOverlay === "workspace-menu" || overlays.activeOverlay === "workspaces";
  const worktreesByWorkspace = useWorktreeListings(model.workspaces, { enabled: switcherOpen });
  const tray = desktopShellBridge()?.attention?.tray === true;
  const closeBehavior = useQuery({
    ...settingsGeneralOptions(),
    enabled: tray,
    select: settings => settings.config.desktop?.close_behavior,
  });
  const attention = useOsAttention(
    model.runtimeWorkspace,
    model.sessionCatalogStreamStatus,
    // The archive shelf narrows only the modal query, which the shell's attention does not run.
    false,
    false
  );
  const jumpToSession = useAttentionJump();
  const { workingSessionsByWorkspace, trayWorking } = useWorkspaceWorkingSessions(
    switcherOpen,
    tray ? attention.workingProfileIds : undefined
  );
  useDocumentTitleBadge(attention.notificationCount, trayWorking, closeBehavior.data);
  useAttentionNotifier({
    sections: attention.sections,
    sectionsComplete: attention.notificationsComplete,
    sectionsCurrent: !attention.attentionSessionsDisconnected,
    streamLive: model.sessionCatalogStreamStatus === "live",
    focusedSessionId: useFocusedSessionId(),
    focusedTerminalId: useFocusedTerminalId(),
    onOpenBell: () => overlays.setOverlayOpen("bell", true),
    bellOpen: overlays.activeOverlay === "bell",
    presentToast: options.presentAttentionToast,
  });
  const reducedMotion = useOsDocumentReducedMotion();
  const transition = useDesktopTransitionIntent();
  const { manager, coordinator } = useOsShell();
  const openFiles = useOpenFilesApp();
  const paletteRegistry = usePaletteRegistry();
  const switchProfile = useSwitchProfile();
  const shortcutLabels = useDesktop(state => {
    const effective = state.windowManagerConfig?.effectiveShortcuts;
    const platform = typeof navigator === "undefined" ? "" : navigator.platform;
    return {
      workspacePicker: shortcutActionLabel(effective, "workspace.picker", platform),
      globalScope: shortcutActionLabel(effective, "scope.global.toggle", platform),
    };
  }, shallowEqual);
  // Keycaps for the desktops overview: `desktop.switch.1…9` by position.
  const effectiveShortcuts = useDesktop(state => state.windowManagerConfig?.effectiveShortcuts);
  const desktopSwitchShortcuts = Array.from({ length: 9 }, (_, index) =>
    shortcutActionLabel(
      effectiveShortcuts,
      `desktop.switch.${index + 1}`,
      typeof navigator === "undefined" ? "" : navigator.platform
    )
  );
  const pager = useDesktopPager(attention.sections.needsYou);

  // The shell's half of the dispatch seam: what a `client_op` is allowed to
  // reach in this client. The seam owns which operation runs; this owns what it
  // can touch.
  const reopenClosed = useReopenClosed();
  const paletteShell: PaletteShellHandlers = {
    openPalette: () => overlays.toggleOverlay("palette"),
    openPaletteView: viewId => {
      // Opening resets the stack to the root, so the push has to follow it.
      overlays.setOverlayOpen("palette", true);
      openPaletteView(viewId);
    },
    openCheatsheet: () => overlays.setOverlayOpen("shortcuts", true),
    openLeftRunning: () => overlays.setOverlayOpen("left-running", true),
    openDesktops: () => overlays.toggleOverlay("desktops"),
    openWorkspaces: () => overlays.toggleOverlay("workspaces"),
    openNewSession: options.onNewSession,
    toggleSessions: () => overlays.toggleOverlay("sessions"),
    // ⌘B and the palette toggle act on the rail the operator is looking at: the focused window's.
    toggleSidebar: () => options.sessionControls.current?.sidebar.toggle(),
    toggleAllProjects: model.toggleAllProjects,
    useProfile: (profile, beforeSwitch) => {
      if (profile === "") return;
      const view = { kind: "profile", profile } as const;
      if (beforeSwitch === undefined) {
        switchProfile.mutate(view);
        return;
      }
      return switchProfile.prepare(view).then(activate => {
        beforeSwitch();
        activate();
      });
    },
    cycleWorkspace: direction => {
      const target = adjacentShortcutItem(model.workspaces, model.activeWorkspaceId, direction);
      if (target) model.setActiveWorkspaceId(target.id);
    },
    cycleSession: direction => {
      const state = manager.getState();
      // A board showing a session in its drawer steps through its own cards.
      if (cycleSessionBoardDrawer(state.focusedId, direction)) return;
      // An open session rail in the focused window walks its headers and rows.
      const rail =
        state.focusedId === null
          ? null
          : document.querySelector(
              `[data-window-id="${CSS.escape(state.focusedId)}"] [data-session-rail][data-state="open"]`
            );
      if (rail !== null) {
        if (!walkSessionList(rail, direction, focusedSessionId(state))) {
          notifyUser({
            message: m.shell_commands_no_other_visible_session({}, { locale }),
            tone: "info",
          });
        }
        return;
      }
      const controls = options.sessionControls.current;
      if (controls === null) return;
      const { listView, sidebar } = controls;
      const visibleSessions = sessionListVisibleOrder(
        listView,
        {
          queryClient,
          sessions: listView.catalog?.sessions ?? attention.sessions,
          collapsedThreadIds: sessionThreadFolds({
            ...sidebar,
            filtering: (listView.search ?? "").trim() !== "",
            archive: listView.shelf === "archive",
            contextOpen: listView.filtering,
            currentRowKey: focusedSessionRowKey(state),
          }).collapsedThreads,
          collapsedFolderIds: sidebar.folderFolds,
        },
        locale
      );
      const target = adjacentShortcutItem<SessionPayload>(
        visibleSessions,
        focusedSessionId(state),
        direction
      );
      if (target) {
        // Previous/Next session walks the list: the keyboard does not move into the composer.
        withoutSessionComposerFocus(() =>
          jumpToSession({
            sessionId: target.id,
            agentName: target.agent_name,
            workspaceId: target.workspace_id ?? "",
          })
        );
      } else {
        notifyUser({
          message: m.shell_commands_no_other_visible_session({}, { locale }),
          tone: "info",
        });
      }
    },
    focusAttention: () => {
      const target = shortcutAttentionTarget(attention.sections);
      if (target) {
        jumpToSession({
          sessionId: target.id,
          agentName: target.agentName,
          workspaceId: target.workspaceId,
        });
      } else {
        notifyUser({
          message: m.shell_commands_no_session_needs_attention({}, { locale }),
          tone: "info",
        });
      }
    },
    openNewTab: afterWindowId => {
      void completePaletteNewTabOpen({
        closePalette: () => overlays.setOverlayOpen("palette", false),
        afterWindowId,
        userOpen: target => coordinator.userOpen(target),
      });
    },
    reopenClosed,
    openSplit: splitEdge => {
      void completePaletteSplitOpen({
        closePalette: () => overlays.setOverlayOpen("palette", false),
        splitEdge,
        userOpen: target => coordinator.userOpen(target),
      });
    },
    // Chords and palette commands: the keyboard follows the window they activate (#1655).
    activateWindow: windowId => void coordinator.userFocus(windowId, { keyboard: true }),
    focusDirection: direction => void coordinator.followKeyboard(manager.focusDirection(direction)),
    // The seam already recorded which step it needs; raising the overlay is all
    // that is left, and it must not toggle a palette that is already open.
    openPaletteExecution: () => overlays.setOverlayOpen("palette", true),
  };
  const paletteDispatch = useCmdPaletteDispatch({
    registry: paletteRegistry,
    workspaceId: model.runtimeWorkspaceId,
    shell: paletteShell,
    openApp: (app, route) => {
      // "Open project files" and the Go menu name a project only through `/files/<id>`.
      if (app === "files" && openFiles !== null) openFiles(filesRouteProject(route));
      else void coordinator.userOpen({ app, ...(route ? { route } : {}) });
    },
    ...paletteInvokeIdentity(options.client),
  });
  const onDesktopSummon = useEffectEvent((payload: DesktopShellEventMap["shell:summon"]) => {
    const dialog = openShellDialog();
    if (dialog !== null) {
      dialog.focus();
      return;
    }
    if (payload.command_id === "attention.open") {
      overlays.setOverlayOpen("bell", true);
      return;
    }
    overlays.setOverlayOpen("palette", true);
    if (payload.command_id !== "palette.summon.global") {
      void paletteDispatch.runById(payload.command_id);
    }
  });
  useEffect(() => subscribeDesktopSummon(onDesktopSummon), []);
  const onPaletteViewRaise = useEffectEvent((viewId: PaletteViewId) => {
    paletteShell.openPaletteView(viewId);
  });
  useEffect(() => subscribePaletteViewRaise(onPaletteViewRaise), []);
  const onPaletteCommand = useEffectEvent((commandId: string) => {
    if (!firstRun) void paletteDispatch.runById(commandId);
  });
  useEffect(() => subscribePaletteCommands(onPaletteCommand), []);
  // The daemon forwards agent-initiated client operations over the same
  // channel; they enter the same table as ⌘W and the palette row (SI-17).
  const executeClientOp = useEffectEvent(paletteDispatch.executeClientOp);
  useEffect(
    () =>
      options.clientCommandChannel.connect((op, payload, reply) =>
        executeClientOp(op, payload, reply)
      ),
    [options.clientCommandChannel]
  );

  useOsShortcuts(paletteRegistry, commandId => void paletteDispatch.runById(commandId), {
    enabled: !firstRun,
    overlayCommandIds:
      overlays.activeOverlay === null ? undefined : OVERLAY_COMMAND_IDS[overlays.activeOverlay],
    onEscape: () => {
      if (overlays.activeOverlay !== null || hasOpenDialog()) return;
      desktopRef.current?.focus();
    },
  });

  return {
    attention,
    desktop,
    desktopRef,
    manager,
    onDesktopManagerOpenChange: setDesktopManagerOpen,
    desktopSwitchShortcuts,
    onOpenDesktopOverview: openDesktopOverview,
    onTransitionComplete: completeDesktopTransition,
    overlays,
    pager,
    paletteDispatch,
    reducedMotion,
    shortcutLabels,
    transition,
    workingSessionsByWorkspace,
    worktreesByWorkspace,
  };
}
