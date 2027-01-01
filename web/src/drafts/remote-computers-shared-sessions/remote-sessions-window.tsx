import { ArrowRight, MessageSquare, TriangleAlert } from "@compozy/ui/icons";
import { useState, type ReactNode } from "react";

import { cn, StateGlyph, type TopbarSlotValue } from "@compozy/ui";

import { ComputerChip } from "@/systems/computers/components/computer-chip";
import type { ComputerFixture } from "@/systems/computers/mocks/remote-computers-fixtures";
import type {
  RemoteSessionRowEntry,
  TranscriptTurnFixture,
} from "@/systems/computers/mocks/remote-computers-fixtures-sessions";
import { SessionViewToggle } from "@/systems/session/components/session-board/session-view-toggle";
import { WorkspaceBadge } from "@/systems/workspace/components/workspace-badge";

import { DraftShell } from "../always-on-agents-shared/draft-shell";
import { useMediaQuery } from "../always-on-agents-shared/hooks/use-media-query";
import { DraftComposer } from "../always-on-agents-shared/transcript";
import { RemoteSessionActions } from "./remote-session-actions";
import {
  RemoteSessionsSidebar,
  type RemoteSessionsSidebarProps,
  type PerComputerErrorBlock,
  type PerComputerLoadingBlock,
  type PerComputerPaginationBlock,
} from "./remote-sessions-sidebar";
import {
  RemoteSessionComposerBanner,
  RemoteSessionTranscript,
  RemoteSessionsRail,
} from "./remote-sessions-window-parts";

const DRAWER_MEDIA_QUERY = "(max-width: 879.98px)";

export interface RemoteSessionsWindowProps {
  sessions: readonly RemoteSessionRowEntry[];
  activeSession: RemoteSessionRowEntry;
  /** Computer object for the active session when remote; `null` when local. */
  activeComputer: ComputerFixture | null;
  transcript: readonly TranscriptTurnFixture[];
  /** Shows the working streaming indicator under the transcript. */
  isWorking?: boolean;
  /** Opens the header ComputerChip popover initially. */
  computerChipOpen?: boolean;
  /** Shows the `remote_entitlement_unavailable` Pro-ended mid-session pause state. */
  entitlementPaused?: boolean;
  initialGroupBy?: "none" | "project";
  loadingComputers?: readonly PerComputerLoadingBlock[];
  failedComputers?: readonly PerComputerErrorBlock[];
  perComputerMore?: readonly PerComputerPaginationBlock[];
  /** Dialogs or search overlays rendered over the full window. */
  overlay?: ReactNode;
  /** A notice above the window. */
  notice?: ReactNode;
  /** The system bar's update control. */
  updateIndicator?: ReactNode;
  /** Replaces the plain Terminal button of the window head. */
  terminalControl?: ReactNode;
  onViewChange?: (view: "list" | "kanban") => void;
  onNewSession?: () => void;
  /**
   * Hosted-route web app (U8): the computer that serves this browser tab. It is "this computer"
   * to the app, so its sessions stay local and copy names it instead of "This computer".
   */
  hostName?: string;
  /** Hosted-route web app: the tab lost its connection to `hostName` (read-only, reconnecting). */
  hostConnectionLost?: boolean;
  /** Hosted-route web app: the browser device's scopes allow the terminal. */
  canOperateTerminal?: boolean;
  /** Replaces the session `ComputerChip` in the window topbar (the hosted computer picker). */
  topbarContext?: ReactNode;
  /** Project chip in the system bar. */
  scope?: string;
  /** Root sizing override, e.g. `h-full` inside a browser frame. */
  className?: string;
  /** Replaces the plain turns with a richer transcript (tool rows, dividers, markers). */
  transcriptSlot?: ReactNode;
  /** Composer overrides: a dock above it, its placeholder, a locked input, the processes control. */
  composer?: RemoteSessionComposerOverrides;
  /** The window head's status zone (the session status line). */
  topbarStatus?: ReactNode;
  /** Trailing content of a sidebar row, e.g. the row's `…` menu. */
  renderRowEnd?: (entry: RemoteSessionRowEntry) => ReactNode;
  /** The sidebar shelf: `archive` lists the archived sessions. */
  sidebarShelf?: RemoteSessionsSidebarProps["shelf"];
}

export interface RemoteSessionComposerOverrides {
  above?: ReactNode;
  placeholder?: string;
  disabled?: boolean;
  processControl?: ReactNode;
  /** Replaces the whole composer, for example the moved banner of a read-only copy. */
  replace?: ReactNode;
}

const TOPBAR_STATES = {
  running: "running",
  attention: "attention",
  done: "done",
  idle: "idle",
} as const;

const SESSION_MODELS = {
  codex: "gpt-6-astra",
  claude: "claude-opus-5-5",
} as const;

function RemoteSessionComputerChip({
  computer,
  defaultOpen,
  entitlementPaused,
  reconnecting,
  onReconnect,
}: {
  computer: ComputerFixture;
  defaultOpen: boolean;
  entitlementPaused: boolean;
  reconnecting: boolean;
  onReconnect?: () => void;
}) {
  const status = entitlementPaused ? "needs_pro" : reconnecting ? "connecting" : computer.status;
  return (
    <ComputerChip
      computer={{ ...computer, status }}
      defaultOpen={defaultOpen}
      onOpenDetails={() => undefined}
      onReconnect={onReconnect}
      onUpgrade={entitlementPaused ? () => undefined : undefined}
    />
  );
}

function RemoteSessionComposer({
  computerName,
  isOffline,
  entitlementPaused,
  reconnecting,
  onReconnect,
  provider,
  overrides,
}: {
  computerName: string;
  isOffline: boolean;
  entitlementPaused: boolean;
  reconnecting: boolean;
  onReconnect: () => void;
  provider: RemoteSessionRowEntry["provider"];
  overrides?: RemoteSessionComposerOverrides;
}) {
  if (overrides?.replace) return overrides.replace;
  const locked = isOffline || entitlementPaused;
  const disabled = overrides?.disabled ?? locked;
  const placeholder =
    overrides?.placeholder ??
    (isOffline
      ? `${computerName} is offline`
      : entitlementPaused
        ? `${computerName} needs Pro to send messages`
        : `Message Claude on ${computerName}`);
  return (
    <DraftComposer
      above={
        overrides?.above ??
        (locked ? (
          <RemoteSessionComposerBanner
            computerName={computerName}
            entitlementPaused={entitlementPaused}
            isOffline={isOffline}
            onReconnect={onReconnect}
            reconnecting={reconnecting}
          />
        ) : undefined)
      }
      disabled={disabled}
      placeholder={placeholder}
      processControl={overrides?.processControl}
      runtime={{ provider, model: SESSION_MODELS[provider] }}
    />
  );
}

function remoteSessionTopbar({
  activeSession,
  activeComputer,
  isOffline,
  isDrawer,
  composerDisabled,
  topbarContext,
  topbarStatus,
  computerChipOpen,
  entitlementPaused,
  reconnect,
  reconnecting,
  canOperateTerminal,
  toggleRail,
  railOpen,
  onViewChange,
  terminalControl,
}: Pick<
  RemoteSessionsWindowProps,
  | "activeSession"
  | "activeComputer"
  | "topbarContext"
  | "topbarStatus"
  | "canOperateTerminal"
  | "onViewChange"
  | "terminalControl"
> & {
  computerChipOpen: boolean;
  entitlementPaused: boolean;
  isOffline: boolean;
  isDrawer: boolean;
  composerDisabled: boolean;
  reconnect: () => void;
  reconnecting: boolean;
  toggleRail: () => void;
  railOpen: boolean;
}): TopbarSlotValue {
  const topbarGlyph = activeSession.movedTo ? (
    <ArrowRight aria-hidden="true" className="size-3.5 text-subtle" />
  ) : activeSession.state === "attention" && !isOffline ? (
    <TriangleAlert aria-hidden="true" className="size-3.5 text-attn" />
  ) : (
    <StateGlyph size="sm" state={isOffline ? "idle" : TOPBAR_STATES[activeSession.state]} />
  );

  return {
    glyph: topbarGlyph,
    glyphPresentation: "state",
    crumb: activeSession.title,
    status: topbarStatus,
    context:
      topbarContext ??
      (activeComputer ? (
        <RemoteSessionComputerChip
          computer={activeComputer}
          defaultOpen={computerChipOpen}
          entitlementPaused={entitlementPaused}
          onReconnect={isOffline ? reconnect : undefined}
          reconnecting={reconnecting}
        />
      ) : undefined),
    actions: (
      <RemoteSessionActions
        canOperateTerminal={canOperateTerminal}
        compact={isDrawer}
        computer={activeComputer}
        disabled={composerDisabled}
        isRunning={activeSession.state === "running"}
        onToggleRail={toggleRail}
        railOpen={railOpen}
        terminalControl={terminalControl}
      />
    ),
    overflow: isDrawer ? undefined : (
      <SessionViewToggle
        onValueChange={next => next !== "map" && onViewChange?.(next)}
        value="list"
      />
    ),
  };
}

/**
 * Full CompozyOS Sessions window for remote-computer and move review:
 * - Composes `DraftShell`, `RemoteSessionsSidebar`, real window `Topbar` with `ComputerChip`
 * - Collapses the sidebar into an on-demand drawer below 880px so narrow viewports keep full pane width
 * - Keeps dock badge and bell count synchronized with live attention rows in the sidebar
 */
export function RemoteSessionsWindow({
  sessions,
  activeSession,
  activeComputer,
  transcript,
  isWorking = false,
  computerChipOpen = false,
  entitlementPaused = false,
  initialGroupBy = "none",
  loadingComputers,
  failedComputers,
  perComputerMore,
  overlay,
  notice,
  updateIndicator,
  terminalControl,
  onViewChange,
  onNewSession,
  hostName,
  hostConnectionLost = false,
  canOperateTerminal,
  topbarContext,
  scope = "All projects",
  className,
  transcriptSlot,
  composer,
  topbarStatus,
  renderRowEnd,
  sidebarShelf,
}: RemoteSessionsWindowProps) {
  const isDrawer = useMediaQuery(DRAWER_MEDIA_QUERY);
  const [desktopRailOpen, setDesktopRailOpen] = useState(true);
  const [drawerOpen, setDrawerOpen] = useState(false);
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const [reconnecting, setReconnecting] = useState(false);

  const railOpen = isDrawer ? drawerOpen : desktopRailOpen;
  const toggleRail = () => {
    if (isDrawer) {
      setDrawerOpen(open => !open);
    } else {
      setDesktopRailOpen(open => !open);
    }
  };

  const isOffline = activeComputer?.status === "offline" || hostConnectionLost;
  const composerDisabled = isOffline || entitlementPaused;
  const computerName = activeComputer?.name ?? hostName ?? "This computer";
  const reconnect = () => setReconnecting(true);
  const needsYouCount = sessions.filter(
    entry => !entry.computerOffline && !entry.movedTo && entry.state === "attention"
  ).length;

  const topbar = remoteSessionTopbar({
    activeSession,
    activeComputer,
    isOffline,
    isDrawer,
    composerDisabled,
    topbarContext,
    topbarStatus,
    computerChipOpen,
    entitlementPaused,
    reconnect,
    reconnecting,
    canOperateTerminal,
    toggleRail,
    railOpen,
    onViewChange,
    terminalControl,
  });

  const sidebarNode = (
    <RemoteSessionsSidebar
      activeSessionId={selectedId ?? activeSession.id}
      failedComputers={failedComputers}
      initialGroupBy={initialGroupBy}
      loadingComputers={loadingComputers}
      localName={hostName}
      onNewSession={onNewSession}
      onSelectSession={item => {
        setSelectedId(item.id);
        if (isDrawer) setDrawerOpen(false);
      }}
      perComputerMore={perComputerMore}
      renderRowEnd={renderRowEnd}
      sessions={sessions}
      shelf={sidebarShelf}
    />
  );

  return (
    <DraftShell
      app="sessions"
      className={className}
      glyph={<MessageSquare />}
      leading={
        isDrawer ? undefined : (
          <WorkspaceBadge
            identity={{ kind: "project", name: activeSession.project }}
            variant="chrome"
          />
        )
      }
      notice={notice}
      notifications={needsYouCount}
      overlay={overlay}
      scope={scope}
      sessionBadge={needsYouCount}
      title={activeSession.title}
      topbar={topbar}
      updateIndicator={updateIndicator}
    >
      <div className="relative flex min-h-0 min-w-0 flex-1">
        <RemoteSessionsRail drawer={isDrawer} open={railOpen} onClose={() => setDrawerOpen(false)}>
          {sidebarNode}
        </RemoteSessionsRail>

        <div
          className={cn(
            "flex min-w-0 flex-1 flex-col bg-canvas",
            !isDrawer && railOpen && "border-l border-line"
          )}
        >
          {transcriptSlot ?? (
            <RemoteSessionTranscript
              transcript={transcript}
              workingLabel={isWorking && !composerDisabled ? `Claude on ${computerName}` : null}
            />
          )}

          <RemoteSessionComposer
            computerName={computerName}
            entitlementPaused={entitlementPaused}
            isOffline={isOffline}
            onReconnect={reconnect}
            overrides={composer}
            provider={activeSession.provider}
            reconnecting={reconnecting}
          />
        </div>
      </div>
    </DraftShell>
  );
}
