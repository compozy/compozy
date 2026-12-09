import {
  FileDiff,
  FolderOpen,
  MessageSquare,
  RefreshCw,
  Sparkles,
  SquareTerminal,
  TriangleAlert,
  WifiOff,
} from "@compozy/ui/icons";
import { useState, type ReactNode } from "react";

import {
  Button,
  Spinner,
  StateGlyph,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
  type TopbarSlotValue,
} from "@compozy/ui";

import { ComputerChip } from "@/systems/computers/components/computer-chip";
import type { ComputerFixture } from "@/systems/computers/mocks/remote-computers-fixtures";
import type {
  RemoteSessionRowEntry,
  TranscriptTurnFixture,
} from "@/systems/computers/mocks/remote-computers-fixtures-sessions";
import { SessionViewToggle } from "@/systems/session/components/session-board/session-view-toggle";
import { SessionPanelToggle } from "@/systems/session/components/session-panel-toggle";
import { SessionPrimaryAction } from "@/systems/session/components/session-primary-action";
import { WorkspaceBadge } from "@/systems/workspace/components/workspace-badge";

import { DraftShell } from "../always-on-agents-shared/draft-shell";
import {
  AgentTurn,
  DraftComposer,
  TranscriptColumn,
  UserTurn,
  WorkingLine,
} from "../always-on-agents-shared/transcript";
import {
  RemoteSessionsSidebar,
  type RemoteSessionsSidebarProps,
  type PerComputerErrorBlock,
  type PerComputerLoadingBlock,
  type PerComputerPaginationBlock,
} from "./remote-sessions-sidebar";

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

function RemoteSessionToolButton({
  label,
  disabled,
  children,
}: {
  label: string;
  disabled: boolean;
  children: ReactNode;
}) {
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <Button
            aria-label={label}
            disabled={disabled}
            size="icon-sm"
            type="button"
            variant="quiet"
          />
        }
      >
        {children}
      </TooltipTrigger>
      <TooltipContent>{label}</TooltipContent>
    </Tooltip>
  );
}

function RemoteSessionActions({
  computer,
  canOperateTerminal,
  disabled,
  isRunning,
  railOpen,
  onToggleRail,
}: {
  computer: ComputerFixture | null;
  canOperateTerminal?: boolean;
  disabled: boolean;
  isRunning: boolean;
  railOpen: boolean;
  onToggleRail: () => void;
}) {
  const suffix = computer ? ` on ${computer.name}` : "";
  const hasTerminalScope =
    canOperateTerminal ?? (!computer || computer.scopes.includes("terminal:operate"));
  const hasFilesScope = !computer || computer.scopes.includes("files:read");
  return (
    <>
      {hasTerminalScope && (
        <RemoteSessionToolButton disabled={disabled} label={`Terminal${suffix}`}>
          <SquareTerminal aria-hidden="true" className="size-4" />
        </RemoteSessionToolButton>
      )}
      {hasFilesScope && (
        <>
          <RemoteSessionToolButton disabled={disabled} label={`Files${suffix}`}>
            <FolderOpen aria-hidden="true" className="size-4" />
          </RemoteSessionToolButton>
          <RemoteSessionToolButton disabled={disabled} label={`Review${suffix}`}>
            <FileDiff aria-hidden="true" className="size-4" />
          </RemoteSessionToolButton>
        </>
      )}
      {!disabled && isRunning && (
        <SessionPrimaryAction
          controlsBusy={false}
          isStopping={false}
          isUnarchiving={false}
          onStop={() => undefined}
          onUnarchive={() => undefined}
          showStopAction
          showUnarchiveAction={false}
        />
      )}
      <SessionPanelToggle onToggle={onToggleRail} open={railOpen} panel="sidebar" />
      <SessionPanelToggle onToggle={() => undefined} open={false} panel="inspector" />
    </>
  );
}

function RemoteSessionComposerBanner({
  computerName,
  isOffline,
  entitlementPaused,
  reconnecting,
  onReconnect,
}: {
  computerName: string;
  isOffline: boolean;
  entitlementPaused: boolean;
  reconnecting: boolean;
  onReconnect: () => void;
}) {
  if (isOffline) {
    return (
      <div
        className="flex items-center justify-between gap-3 rounded-md border border-warning/25 bg-warning-tint px-3 py-1.5 text-small-body"
        data-testid="remote-offline-composer-banner"
        role="status"
      >
        <span className="flex min-w-0 items-center gap-2 text-fg-2">
          <WifiOff aria-hidden="true" className="size-3.5 shrink-0 text-warning" />
          <span className="truncate">
            <span className="font-medium text-fg">{computerName} is offline.</span> Showing the last
            messages loaded in this session.
          </span>
        </span>
        <Button
          className="shrink-0"
          disabled={reconnecting}
          onClick={onReconnect}
          size="xs"
          type="button"
          variant="secondary"
        >
          {reconnecting ? (
            <Spinner aria-hidden="true" data-icon="inline-start" />
          ) : (
            <RefreshCw aria-hidden="true" data-icon="inline-start" />
          )}
          {reconnecting ? "Reconnecting…" : "Reconnect"}
        </Button>
      </div>
    );
  }
  if (!entitlementPaused) return null;
  return (
    <div
      className="flex items-center justify-between gap-3 rounded-md border border-line bg-surface-2 px-3 py-1.5 text-small-body"
      data-testid="remote-entitlement-paused-banner"
      role="status"
    >
      <span className="flex min-w-0 items-center gap-2 text-fg-2">
        <TriangleAlert aria-hidden="true" className="size-3.5 shrink-0 text-warning" />
        <span className="truncate">
          <span className="font-medium text-fg">Remote access paused:</span> your Pro plan ended.
          Running agents on {computerName} keep running.
        </span>
      </span>
      <Button className="shrink-0" size="xs" type="button" variant="default">
        <Sparkles aria-hidden="true" data-icon="inline-start" />
        Upgrade
      </Button>
    </div>
  );
}

function RemoteSessionTranscript({
  transcript,
  workingLabel,
}: {
  transcript: readonly TranscriptTurnFixture[];
  workingLabel: string | null;
}) {
  return (
    <TranscriptColumn>
      {transcript.map(turn =>
        turn.role === "user" ? (
          <UserTurn key={turn.id}>{turn.text}</UserTurn>
        ) : (
          <div className="flex flex-col gap-2.5" key={turn.id}>
            {turn.toolLine && (
              <div className="inline-flex w-fit items-center gap-2 rounded-md border border-line-soft bg-sunken px-3 py-1.5 font-mono text-eyebrow text-muted-foreground">
                <StateGlyph size="sm" state="done" />
                <span>{turn.toolLine}</span>
              </div>
            )}
            <AgentTurn>{turn.text}</AgentTurn>
          </div>
        )
      )}
      {workingLabel && <WorkingLine who={workingLabel} />}
    </TranscriptColumn>
  );
}

const TOPBAR_STATES = {
  running: "running",
  attention: "attention",
  done: "done",
  idle: "done",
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
      processControl={overrides?.processControl}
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
      runtime={{ provider, model: SESSION_MODELS[provider] }}
    />
  );
}

/**
 * Full CompozyOS Sessions window for remote-computer review (Screens 05 & 06):
 * - Composes `DraftShell`, `RemoteSessionsSidebar`, real window `Topbar` with `ComputerChip`
 * - Truthfully omits client-OS actions (`Open in editor`, `Reveal in Finder`) on remote sessions
 * - Truthfully omits `Terminal` when device lacks `terminal:operate` scope (US-011 EC-1)
 * - Renders read-only offline banner + disabled composer when the remote computer is offline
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
  const [railOpen, setRailOpen] = useState(true);
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const [reconnecting, setReconnecting] = useState(false);

  const isOffline = activeComputer?.status === "offline" || hostConnectionLost;
  const composerDisabled = isOffline || entitlementPaused;

  const computerName = activeComputer?.name ?? hostName ?? "This computer";
  const reconnect = () => setReconnecting(true);

  const topbar: TopbarSlotValue = {
    glyph: <StateGlyph size="sm" state={isOffline ? "idle" : TOPBAR_STATES[activeSession.state]} />,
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
        computer={activeComputer}
        disabled={composerDisabled}
        isRunning={activeSession.state === "running"}
        onToggleRail={() => setRailOpen(open => !open)}
        railOpen={railOpen}
      />
    ),
    overflow: <SessionViewToggle onValueChange={next => onViewChange?.(next)} value="list" />,
  };

  return (
    <DraftShell
      app="sessions"
      glyph={<MessageSquare />}
      leading={
        <WorkspaceBadge
          identity={{ kind: "project", name: activeSession.project }}
          variant="chrome"
        />
      }
      overlay={overlay}
      className={className}
      scope={scope}
      sessionBadge={2}
      title={activeSession.title}
      topbar={topbar}
    >
      <div className="flex min-h-0 min-w-0 flex-1">
        {railOpen ? (
          <RemoteSessionsSidebar
            activeSessionId={selectedId ?? activeSession.id}
            failedComputers={failedComputers}
            initialGroupBy={initialGroupBy}
            localName={hostName}
            renderRowEnd={renderRowEnd}
            shelf={sidebarShelf}
            loadingComputers={loadingComputers}
            onNewSession={onNewSession}
            onSelectSession={item => setSelectedId(item.id)}
            perComputerMore={perComputerMore}
            sessions={sessions}
          />
        ) : null}

        <div className="flex min-w-0 flex-1 flex-col border-l border-line bg-canvas">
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
