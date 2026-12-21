"use client";

import { useLocale } from "@compozy/i18n/react";
import {
  TerminalView,
  type TerminalEngineLoader,
  type TerminalSelectionRange,
  type TerminalViewHandle,
} from "@compozy/ui";
import type { ReactNode } from "react";

import { useTerminalClipboard } from "../hooks/use-terminal-clipboard";
import { terminalLinks, type TerminalFileLinks } from "../lib/terminal-links";
import { TerminalContextMenu, type TerminalMenuActions } from "./terminal-context-menu";
import { TerminalPasteDialog } from "./terminal-paste-dialog";
import type { TerminalAttachment } from "../hooks/use-terminal-attachment";
import { useTerminalAppearance } from "../hooks/use-terminal-window-host";
import { useTerminalPaneStatus } from "../hooks/use-terminal-pane-status";
import { useTerminalSelection } from "../hooks/use-terminal-selection";
import { terminalRetentionNote } from "../lib/terminal-exit";
import { terminalQuoteFromSelection } from "../lib/terminal-quote";
import { TERMINAL_MIN_COLS, TERMINAL_MIN_ROWS } from "../lib/terminal-wire";
import type { TerminalPaneState } from "../stores/terminal-store";
import type { TerminalInfo } from "../types";
import { useTerminalSearch } from "../hooks/use-terminal-search";
import { TerminalSearch } from "./terminal-search";
import { TerminalScrollToBottom } from "./terminal-scroll-to-bottom";
import { TerminalConnectingLine } from "./terminal-connecting-line";
import { TerminalSelectionActions } from "./terminal-quote-block";
import { TerminalExitBar, TerminalSizeVoteBar } from "./terminal-exit-bar";
import { TerminalGapSeam, TerminalStreamNotice } from "./terminal-notices";
import { terminalDisplayTitle } from "../lib/terminal-copy";
import type { TerminalDirectoryActions } from "../lib/terminal-window-actions";

export interface TerminalPaneProps {
  terminal: TerminalInfo;
  /** Presentation attachments remain non-interactive. */
  readOnly?: boolean;
  visible?: boolean;
  /** The connection's identity key, so a switch cannot share a buffer. */
  instanceId: string;
  /** What the stream has said about this terminal so far. */
  pane: TerminalPaneState | undefined;
  /** The live connection, owned by the window body. */
  attachment: TerminalAttachment;
  handleRef: React.RefObject<TerminalViewHandle | null>;
  /** `[terminal].exit_retention`, in milliseconds. Omit when unknown. */
  exitRetentionMs?: number;
  /** Replaces the emulator. Tests and playback harnesses only. */
  engineLoader?: TerminalEngineLoader;
  /** The host runs this keystroke from the terminal, so the grid releases it. */
  isHostShortcut?: (event: KeyboardEvent) => boolean;
  /** The gesture a non-empty selection offers. Omit to render no actions. */
  selectionActions?: TerminalPaneSelectionActions;
  menuActions?: TerminalMenuActions;
  files?: TerminalFileLinks;
  directory?: TerminalDirectoryActions;
  onBell?: () => void;
  getDroppedFilePath?: (file: File) => string;
  onSelectionChange?: (selection: TerminalSelectionRange | null) => void;
  onReconnect?: () => void;
  /** Opens the journal when the terminal itself is gone. */
  onViewJournal?: () => void;
  /** Input-request cards, pinned on the same surface as the grid. */
  requestRegion?: ReactNode;
  /**
   * The window has dropped below the anatomy that can host a full grid.
   * Proposals clamp to the protocol minimum rather than a degenerate fit.
   */
  compact?: boolean;
}

/**
 * What this pane's selection can become.
 *
 * Every callback that acts on the selection is handed the range the emulator
 * reported — the terminal, the first and last line, and the text — because a
 * quote that cannot name its lines is not the same artifact `compozy terminal
 * quote --lines A-B` produces.
 */
export interface TerminalPaneSelectionActions {
  hasActiveSession: boolean;
  onSendToConversation: (selection: TerminalSelectionRange) => void;
  onChooseSession: (selection: TerminalSelectionRange) => void;
  onStartSession: (selection: TerminalSelectionRange) => void;
  onCopy: (selection: TerminalSelectionRange) => void;
}

/**
 * One terminal on screen.
 *
 * The emulator paints; the connection decides what it paints. Local input is
 * offered after replay completes unless this is an explicit presentation view.
 */
export function TerminalPane({
  terminal,
  readOnly: presentationOnly = false,
  visible,
  instanceId,
  pane,
  attachment,
  handleRef,
  exitRetentionMs,
  engineLoader,
  isHostShortcut,
  selectionActions,
  menuActions,
  files,
  directory,
  onBell,
  getDroppedFilePath,
  onSelectionChange,
  onReconnect,
  onViewJournal,
  requestRegion,
  compact = false,
}: TerminalPaneProps) {
  const locale = useLocale();

  // A selection is only worth acting on while it exists, so the actions appear
  // with it and leave with it — the range comes from the emulator rather than
  // from a count of newlines, so the numbers match what `--lines` would take.
  const { readSelection, selection } = useTerminalSelection(handleRef, onSelectionChange);
  const readOnly = presentationOnly || !(pane?.inputEnabled ?? false);
  const appearance = useTerminalAppearance();
  const search = useTerminalSearch(handleRef);
  const clipboard = useTerminalClipboard(handleRef, readOnly, terminal.shell, getDroppedFilePath);
  const display = useTerminalPaneStatus(terminal, pane);

  return (
    <div
      className="flex min-h-0 min-w-0 flex-1 flex-col bg-terminal-bg"
      data-compact={compact ? "true" : undefined}
      data-testid={`terminal-pane-${terminal.id}`}
    >
      <div
        className="relative flex min-h-0 min-w-0 flex-1 flex-col"
        onKeyDownCapture={search.onKeyDownCapture}
      >
        {pane?.gap ? <TerminalGapSeam gap={pane.gap} /> : null}
        <TerminalContextMenu
          handleRef={handleRef}
          readOnly={readOnly}
          selectionActions={selectionActions}
          actions={menuActions}
          onFind={search.open}
          onCopy={clipboard.copy}
          onPaste={() => void clipboard.paste()}
        >
          <TerminalView
            {...appearance}
            {...clipboard.handlers}
            linkProvider={line => terminalLinks(line, locale, files)}
            aria-label={terminalDisplayTitle(terminal, locale)}
            className={
              display.awaitingFirstFrame
                ? "invisible px-3.5 pt-2.5 pb-3 font-mono text-terminal tracking-mono"
                : "px-3.5 pt-2.5 pb-3 font-mono text-terminal tracking-mono"
            }
            engineLoader={engineLoader}
            handleRef={handleRef}
            instanceId={instanceId}
            isHostShortcut={isHostShortcut}
            onData={attachment.sendInput}
            onBell={pane?.inputEnabled ? onBell : undefined}
            onProposeDimensions={dimensions => {
              const cols = compact ? TERMINAL_MIN_COLS : dimensions.cols;
              const rows = compact ? TERMINAL_MIN_ROWS : dimensions.rows;
              attachment.proposeDimensions(cols, rows);
            }}
            onSelectionChange={readSelection}
            readOnly={readOnly}
            visible={visible}
            screenReaderMode
          />
        </TerminalContextMenu>
        {clipboard.pending ? (
          <TerminalPasteDialog
            text={clipboard.pending.text}
            onCancel={clipboard.cancel}
            onConfirm={clipboard.confirm}
            restoreFocus={() => handleRef.current?.focus()}
          />
        ) : null}
        {search.initialQuery !== null ? (
          <TerminalSearch
            handleRef={handleRef}
            inputRef={search.inputRef}
            initialQuery={search.initialQuery}
            onClose={search.close}
          />
        ) : null}
        <TerminalScrollToBottom
          key={instanceId}
          handleRef={handleRef}
          raised={!!selection && !!selectionActions && search.initialQuery === null}
        />
        <TerminalPaneConnectionOverlay
          awaitingFirstFrame={display.awaitingFirstFrame}
          show={display.showConnecting}
          status={display.status}
        />
        <TerminalPaneSelectionBar
          actions={selectionActions}
          selection={search.initialQuery !== null ? null : selection}
          terminalId={terminal.id}
        />
      </div>
      {requestRegion}
      <TerminalPaneStreamStatus
        onReconnect={onReconnect}
        onViewJournal={onViewJournal}
        pane={pane}
      />
      <TerminalPaneFooter
        display={display}
        directory={directory}
        exitRetentionMs={exitRetentionMs}
        terminal={terminal}
      />
    </div>
  );
}

function TerminalPaneFooter({
  display,
  directory,
  terminal,
  exitRetentionMs,
}: Pick<TerminalPaneProps, "directory" | "terminal" | "exitRetentionMs"> & {
  display: ReturnType<typeof useTerminalPaneStatus>;
}) {
  const locale = useLocale();
  if (display.exit)
    return (
      <TerminalExitBar
        directory={directory}
        exit={display.exit}
        retentionNote={terminalRetentionNote(
          terminal,
          exitRetentionMs,
          display.retentionNow,
          locale
        )}
        terminal={terminal}
      />
    );
  if (!display.showSizeVote || display.settledCols === null || display.settledRows === null)
    return null;
  return <TerminalSizeVoteBar cols={display.settledCols} rows={display.settledRows} />;
}

function TerminalPaneConnectionOverlay({
  awaitingFirstFrame,
  show,
  status,
}: {
  awaitingFirstFrame: boolean;
  show: boolean;
  status: TerminalPaneState["status"];
}) {
  if (!show) return null;
  return (
    // The emulator canvas forms its own stacking context, so the line needs an
    // explicit layer to actually paint above the cells.
    <div
      className={
        awaitingFirstFrame
          ? "absolute inset-0 z-10 bg-terminal-bg"
          : "pointer-events-none absolute inset-x-0 top-0 z-10"
      }
    >
      <TerminalConnectingLine status={status} />
    </div>
  );
}

function TerminalPaneSelectionBar({
  actions,
  selection,
  terminalId,
}: {
  actions?: TerminalPaneSelectionActions;
  selection: TerminalSelectionRange | null;
  terminalId: string;
}) {
  if (!selection || !actions) return null;
  return (
    <div className="absolute right-3.5 bottom-3 z-10">
      <TerminalSelectionActions
        hasActiveSession={actions.hasActiveSession}
        onChooseSession={() => actions.onChooseSession(selection)}
        onCopy={() => actions.onCopy(selection)}
        onSendToConversation={() => actions.onSendToConversation(selection)}
        onStartSession={() => actions.onStartSession(selection)}
        quote={terminalQuoteFromSelection(terminalId, selection)}
      />
    </div>
  );
}

function TerminalPaneStreamStatus({
  onReconnect,
  onViewJournal,
  pane,
}: Pick<TerminalPaneProps, "onReconnect" | "onViewJournal" | "pane">) {
  if (!pane?.errorCode) return null;
  return (
    <TerminalStreamNotice
      code={pane.errorCode}
      message={pane.errorMessage ?? pane.errorCode}
      onReconnect={onReconnect}
      onViewJournal={onViewJournal}
    />
  );
}
