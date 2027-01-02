"use client";

import * as m from "@compozy/i18n/messages/terminal";
import { useLocale } from "@compozy/i18n/react";
import { AlertCircle } from "@compozy/ui/icons";
import { Button, Empty, type TerminalEngineLoader } from "@compozy/ui";
import { useQuery } from "@tanstack/react-query";
import { useRef } from "react";

import type { ComputerId } from "@/lib/computer-scope";

import type { TerminalAttachmentSocketFactory } from "../hooks/use-terminal-attachment";
import { useTerminalDirectory } from "../hooks/use-terminal-directory";
import { useTerminalWindowBodyController } from "../hooks/use-terminal-window-body-controller";
import { exitNoticeFromTerminal } from "../lib/terminal-exit";
import {
  terminalRetainedOutputQuery,
  terminalScope,
  type TerminalProfileQueryScope,
} from "../lib/query-options";
import { terminalRun } from "../lib/terminal-run";
import { terminalInstanceKey } from "../lib/terminal-scope-key";
import type {
  TerminalEnded,
  TerminalInfo,
  TerminalInputRequest,
  TerminalResolvedInputRequest,
} from "../types";
import { TerminalNotConfirmedBar } from "./terminal-ended-bar";
import { TerminalEndedPane } from "./terminal-ended-pane";
import { TerminalExpiredState, TerminalNotFoundState } from "./terminal-empty-states";
import {
  TerminalHeader,
  type TerminalHeaderProps,
  type TerminalRecordingState,
} from "./terminal-header";
import { TerminalInputRequestStack } from "./terminal-input-request-stack";
import { TerminalPane, type TerminalPaneSelectionActions } from "./terminal-pane";
import { TerminalPipeLogPane } from "./terminal-pipe-log-pane";
import { TerminalEarlierOutput } from "./terminal-saved-output";
import { TerminalPipeLogSkeleton } from "./terminal-skeletons";
import {
  terminalWorktreeLabel,
  type TerminalOwnerSession,
  type TerminalWindowActions,
} from "../lib/terminal-window-actions";

const EMPTY_RESOLVED: readonly TerminalResolvedInputRequest[] = [];

export interface TerminalWindowBodyProps {
  terminal: TerminalInfo;
  viewerId: string | null;
  viewerToken?: string | null;
  viewerWorkspaceId?: string | null;
  workspaceId: string;
  profile: string;
  computerId?: ComputerId;
  headerStatusExtra?: React.ReactNode;
  readOnly?: boolean;
  inputRequests: readonly TerminalInputRequest[];
  resolvedInputRequests?: readonly TerminalResolvedInputRequest[];
  inputRequestTitles?: ReadonlyMap<string, string>;
  /** The host runs this keystroke from the terminal, so the grid releases it. */
  isHostShortcut?: (event: KeyboardEvent) => boolean;
  exitRetentionMs?: number;
  recording: TerminalRecordingState | null;
  pipeOutput?: { lines: readonly string[]; firstLineNumber: number };
  actions: TerminalWindowActions;
  /** Opens the limit dialog when Run again finds the project at its cap. */
  onLimitReached?: () => void;
  /** Opens the pinned journal tab, for a terminal that is no longer there. */
  onViewJournal: () => void;
  socketFactory?: TerminalAttachmentSocketFactory;
  engineLoader?: TerminalEngineLoader;
  hostChrome?: boolean;
  compact?: boolean;
  /** The head has room for the owner or the folder, not for both. */
  narrow?: boolean;
  /** The session whose agent opened this terminal. */
  owner?: TerminalOwnerSession;
  /** `[terminal].detached_ttl`, already phrased when known. */
  detachedTtl?: string;
  terminalCount?: number;
  limit?: number;
}

/**
 * One terminal, live.
 *
 * The head, grid, and questions pinned under it all share one connection.
 */
export function TerminalWindowBody(props: TerminalWindowBodyProps) {
  const { ended } = props.terminal;
  if (ended) return <TerminalEndedWindowBody {...props} ended={ended} />;
  return props.terminal.mode === "pipe" ? (
    <TerminalPipeWindowBody {...props} />
  ) : (
    <TerminalInteractiveWindowBody {...props} />
  );
}

/** A terminal that a restart ended. It has no process, so nothing attaches to it. */
function TerminalEndedWindowBody({
  terminal,
  ended,
  workspaceId,
  profile,
  computerId,
  headerStatusExtra,
  readOnly = false,
  actions,
  onLimitReached,
  onViewJournal,
  hostChrome = false,
  narrow = false,
  owner,
  terminalCount,
  limit,
}: TerminalWindowBodyProps & { ended: TerminalEnded }) {
  const { directory } = useTerminalDirectory({ terminal, actions, profile, readOnly });
  return (
    <>
      <TerminalHeader
        hostChrome={hostChrome}
        limit={limit}
        {...terminalNewTerminalProps(actions, readOnly)}
        worktree={terminalWorktreeLabel(terminal, actions.terminalWorktrees)}
        // Run again keeps this terminal. Restart shell would leave its record behind.
        directory={{ ...directory, onRestart: undefined }}
        narrow={narrow}
        owner={owner}
        onViewJournal={onViewJournal}
        statusExtra={headerStatusExtra}
        terminal={terminal}
        terminalCount={terminalCount}
      />
      <TerminalEndedPane
        computerId={computerId}
        ended={ended}
        focused={actions.focused === true}
        onClose={actions.onCloseWindow}
        onLimitReached={onLimitReached}
        onOpenSettings={actions.onOpenSettings}
        profile={profile}
        readOnly={readOnly}
        terminal={terminal}
        workspaceId={workspaceId}
      />
    </>
  );
}

/** Renders the interactive attachment and process controls without owning managed-window closure. */
function TerminalInteractiveWindowBody({
  terminal,
  viewerId,
  viewerToken,
  viewerWorkspaceId,
  workspaceId,
  profile,
  computerId,
  headerStatusExtra,
  readOnly = false,
  inputRequests,
  resolvedInputRequests = EMPTY_RESOLVED,
  inputRequestTitles,
  isHostShortcut,
  exitRetentionMs,
  recording,
  actions,
  onViewJournal,
  socketFactory,
  engineLoader,
  hostChrome = false,
  compact = false,
  narrow = false,
  owner,
  detachedTtl,
  terminalCount,
  limit,
}: TerminalWindowBodyProps) {
  const requests = useRef<HTMLDivElement>(null);
  function focusRequest() {
    const field = requests.current?.querySelector<HTMLInputElement>("[data-terminal-answer]");
    (field ?? requests.current)?.focus();
  }
  const controller = useTerminalWindowBodyController({
    terminal,
    workspaceId,
    profile,
    computerId,
    viewer:
      viewerId && viewerToken
        ? {
            id: viewerId,
            attachmentToken: viewerToken,
            workspaceId: viewerWorkspaceId ?? undefined,
          }
        : null,
    socketFactory,
    readOnly,
    asksForSecret: inputRequests.some(request => request.redacted),
    actions,
  });
  const instanceId = terminalInstanceKey(
    workspaceId,
    profile,
    terminal.id,
    computerId,
    terminalRun(terminal)
  );
  const { connection } = controller;
  const { pane, attachment, handleRef } = connection;
  const newTerminal = terminalNewTerminalProps(actions, readOnly);
  const goneCode = pane?.errorCode;
  if (goneCode === "terminal_expired" || goneCode === "terminal_not_found") {
    return (
      <>
        <TerminalHeader
          unavailable
          hostChrome={hostChrome}
          limit={limit}
          {...newTerminal}
          worktree={terminalWorktreeLabel(terminal, actions.terminalWorktrees)}
          narrow={narrow}
          onViewJournal={onViewJournal}
          owner={owner}
          recording={recording}
          statusExtra={headerStatusExtra}
          terminal={{ ...terminal, viewers: pane?.viewers ?? terminal.viewers }}
          terminalCount={terminalCount}
        />
        {goneCode === "terminal_expired" ? (
          <TerminalExpiredState
            idleFor={detachedTtl}
            onOpenTerminal={newTerminal.onNewTerminal}
            onViewJournal={onViewJournal}
          />
        ) : (
          <TerminalNotFoundState
            onOpenTerminal={newTerminal.onNewTerminal}
            onViewJournal={onViewJournal}
          />
        )}
      </>
    );
  }

  return (
    <>
      <TerminalHeader
        hostChrome={hostChrome}
        limit={limit}
        {...newTerminal}
        worktree={terminalWorktreeLabel(terminal, actions.terminalWorktrees)}
        activity={controller.activity}
        directory={controller.directory}
        narrow={narrow}
        owner={owner}
        needsInput={inputRequests.length > 0}
        onFocusRequest={!readOnly && inputRequests.length > 0 ? focusRequest : undefined}
        unreadBell={controller.bell.unread}
        onStop={controller.stop}
        onStartRecording={controller.startRecording}
        onStopRecording={controller.stopRecording}
        onViewJournal={onViewJournal}
        recording={recording}
        statusExtra={headerStatusExtra}
        terminal={{ ...terminal, viewers: pane?.viewers ?? terminal.viewers }}
        terminalCount={terminalCount}
      />
      <TerminalEarlierOutput
        scope={terminalScope(workspaceId, profile, false, computerId)}
        terminal={terminal}
      />
      <TerminalPane
        visible={actions.visible}
        focused={actions.focused === true}
        holdingInput={controller.holdingInput}
        onClose={actions.onCloseWindow}
        key={instanceId}
        files={controller.files}
        directory={controller.directory}
        onBell={controller.bell.onBell}
        getDroppedFilePath={actions.getDroppedFilePath}
        menuActions={{
          newShell: newTerminal.onNewTerminal,
          startRecording: recording ? undefined : controller.startRecording,
          stopRecording: recording ? controller.stopRecording : undefined,
        }}
        attachment={attachment}
        compact={compact}
        engineLoader={engineLoader}
        exitRetentionMs={exitRetentionMs}
        handleRef={handleRef}
        instanceId={instanceId}
        isHostShortcut={isHostShortcut}
        readOnly={readOnly}
        onReconnect={connection.reconnect}
        onViewJournal={onViewJournal}
        pane={pane}
        requestRegion={
          <div
            ref={requests}
            tabIndex={-1}
            aria-live="polite"
            className="relative z-10 max-h-1/2 flex-none overflow-y-auto"
            role="status"
          >
            <TerminalInputRequestStack
              canAnswer={!readOnly}
              onAnswer={(request, input) => actions.onAnswerInputRequest(request, input)}
              onReject={request => actions.onRejectInputRequest(request)}
              pending={inputRequests}
              resolved={resolvedInputRequests}
              terminal={terminal}
              titles={inputRequestTitles}
            />
          </div>
        }
        selectionActions={terminalSelectionActions(actions, terminal.id)}
        terminal={terminal}
      />
      <TerminalNotConfirmedBar terminal={terminal} />
    </>
  );
}

/** Renders retained pipe output with Wait and Signal controls under the shared window-close flow. */
function TerminalPipeWindowBody({
  terminal,
  workspaceId,
  profile,
  computerId,
  headerStatusExtra,
  readOnly = false,
  pipeOutput,
  actions,
  onViewJournal,
  hostChrome = false,
  narrow = false,
  owner,
  terminalCount,
  limit,
}: TerminalWindowBodyProps) {
  const scope = terminalScope(workspaceId, profile, false, computerId);
  const { directory } = useTerminalDirectory({ terminal, actions, profile, readOnly });
  const newTerminal = terminalNewTerminalProps(actions, readOnly);
  return (
    <>
      <TerminalHeader
        hostChrome={hostChrome}
        limit={limit}
        {...newTerminal}
        worktree={terminalWorktreeLabel(terminal, actions.terminalWorktrees)}
        directory={directory}
        narrow={narrow}
        owner={owner}
        onSignal={
          readOnly || terminal.state !== "running" ? undefined : () => actions.onStop(terminal.id)
        }
        onViewJournal={onViewJournal}
        onWait={readOnly ? undefined : () => actions.onWait(terminal.id)}
        statusExtra={headerStatusExtra}
        terminal={terminal}
        terminalCount={terminalCount}
      />
      <TerminalEarlierOutput scope={scope} terminal={terminal} />
      {pipeOutput ? (
        <TerminalPipeLogPane
          exit={exitNoticeFromTerminal(terminal)}
          onClose={actions.onCloseWindow}
          firstLineNumber={pipeOutput.firstLineNumber}
          lines={pipeOutput.lines}
          selectionActions={terminalSelectionActions(actions, terminal.id)}
          terminal={terminal}
        />
      ) : (
        <TerminalPipeFetchedOutput actions={actions} scope={scope} terminal={terminal} />
      )}
      <TerminalNotConfirmedBar terminal={terminal} />
    </>
  );
}

function TerminalPipeFetchedOutput({
  actions,
  scope,
  terminal,
}: {
  actions: TerminalWindowActions;
  scope: TerminalProfileQueryScope;
  terminal: TerminalInfo;
}) {
  const locale = useLocale();

  const output = useQuery(terminalRetainedOutputQuery(scope, terminal.id, terminalRun(terminal)));

  // Waiting and failing must never read as an empty log — an empty log is a
  // real state that means the command printed nothing.
  if (output.isPending) {
    return <TerminalPipeLogSkeleton />;
  }
  if (output.error) {
    return (
      <div className="flex min-h-0 flex-1 items-center justify-center px-6 py-10">
        <Empty
          action={
            <Button
              onClick={() => void output.refetch()}
              size="sm"
              type="button"
              variant="secondary"
            >
              {m.terminal_retry({}, { locale })}
            </Button>
          }
          className="max-w-md"
          description={output.error instanceof Error ? output.error.message : undefined}
          icon={AlertCircle}
          title={m.terminal_couldnt_load_the_captured_output({}, { locale })}
        />
      </div>
    );
  }
  return (
    <TerminalPipeLogPane
      exit={exitNoticeFromTerminal(terminal)}
      onClose={actions.onCloseWindow}
      firstLineNumber={1}
      lines={splitTerminalOutput(output.data.content)}
      selectionActions={terminalSelectionActions(actions, terminal.id)}
      terminal={terminal}
    />
  );
}

/** The head's New: another tab, offering the project's worktrees when it has any. */
function terminalNewTerminalProps(
  actions: TerminalWindowActions,
  readOnly: boolean
): Pick<TerminalHeaderProps, "onNewTerminal" | "onNewTerminalIn" | "newTerminalWorktrees"> {
  if (readOnly) return {};
  return {
    onNewTerminal: actions.onOpenTerminalTab ?? actions.onOpenTerminal,
    onNewTerminalIn: actions.onOpenTerminalTabIn,
    newTerminalWorktrees: actions.newTerminalWorktrees,
  };
}

function terminalSelectionActions(
  actions: TerminalWindowActions,
  terminalId: string
): TerminalPaneSelectionActions {
  return {
    hasActiveSession: actions.hasActiveSession,
    onChooseSession: selection => actions.onChooseSession(terminalId, selection),
    onCopy: selection => actions.onCopySelection(terminalId, selection),
    onSendToConversation: selection => actions.onSendSelection(terminalId, selection),
    onStartSession: selection => actions.onStartSession(terminalId, selection),
  };
}

function splitTerminalOutput(content: string): string[] {
  const lines = content.split(/\r?\n/);
  if (lines.at(-1) === "") lines.pop();
  return lines;
}
