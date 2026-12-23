"use client";

import { useLocale } from "@compozy/i18n/react";
import {
  cn,
  TerminalView,
  type TerminalEngineLoader,
  type TerminalSelectionRange,
  type TerminalViewHandle,
} from "@compozy/ui";
import type { KeyboardEvent, ReactNode } from "react";

import { useTerminalAutofocus } from "../hooks/use-terminal-autofocus";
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
import { TerminalConnectingLine, TerminalConnectionMark } from "./terminal-connecting-line";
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
  /** This window has the desktop focus, so its grid can take the keyboard. */
  focused?: boolean;
  /** Keys typed before the first connection wait, so the grid takes them already. */
  holdingInput?: boolean;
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
  /** Closes the window of an ended terminal. */
  onClose?: () => void;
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
  focused = false,
  holdingInput = false,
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
  onClose,
  onViewJournal,
  requestRegion,
  compact = false,
}: TerminalPaneProps) {
  const locale = useLocale();

  // A selection is only worth acting on while it exists, so the actions appear
  // with it and leave with it — the range comes from the emulator rather than
  // from a count of newlines, so the numbers match what `--lines` would take.
  const { readSelection, selection } = useTerminalSelection(handleRef, onSelectionChange);
  const live = pane?.inputEnabled ?? false;
  const readOnly = presentationOnly || !(live || holdingInput);
  const appearance = useTerminalAppearance();
  const search = useTerminalSearch(handleRef);
  const clipboard = useTerminalClipboard(handleRef, readOnly, terminal.shell, getDroppedFilePath);
  const display = useTerminalPaneStatus(terminal, pane);
  const ended = display.exit !== null;
  const { paneRef, claimFocus } = useTerminalAutofocus(handleRef, focused, ended);
  const restart = terminal.mode === "pty" ? directory?.onRestart : undefined;

  function restartOnEnter(event: KeyboardEvent<HTMLDivElement>) {
    if (!ended || !restart || !isPlainEnter(event)) return;
    // Only the grid answers. A button, the search field or a menu keeps its own Enter.
    const grid = event.currentTarget.querySelector('[data-slot="terminal-view"]');
    if (!(event.target instanceof Element) || !event.target.contains(grid)) return;
    if (handleRef.current?.getSelection()) return;
    event.preventDefault();
    restart();
  }

  return (
    <div
      ref={paneRef}
      className="flex min-h-0 min-w-0 flex-1 flex-col bg-terminal-bg"
      data-compact={compact ? "true" : undefined}
      data-testid={`terminal-pane-${terminal.id}`}
    >
      <div
        className="relative flex min-h-0 min-w-0 flex-1 flex-col"
        onKeyDown={restartOnEnter}
        onKeyDownCapture={search.onKeyDownCapture}
      >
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
            // Transparent, not hidden: a hidden grid cannot take the keys typed meanwhile.
            className={cn(
              "font-mono text-terminal tracking-mono",
              display.awaitingFirstFrame && "opacity-0"
            )}
            data-readonly={presentationOnly || !live ? "true" : "false"}
            engineLoader={engineLoader}
            handleRef={handleRef}
            instanceId={instanceId}
            isHostShortcut={isHostShortcut}
            onData={attachment.sendInput}
            onAttached={claimFocus}
            onBell={live ? onBell : undefined}
            onProposeDimensions={dimensions => {
              // Nobody votes on the size of an ended terminal. The bar under the grid takes
              // rows, so this view fits its own copy and the last lines stay on screen.
              if (ended) {
                handleRef.current?.applyDimensions(dimensions);
                return;
              }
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
        <TerminalPaneConnection display={display} gap={pane?.gap ?? null} />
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
        exitRetentionMs={exitRetentionMs}
        onClose={onClose}
        onRestart={restart}
        terminal={terminal}
      />
    </div>
  );
}

function isPlainEnter(event: KeyboardEvent): boolean {
  return (
    event.key === "Enter" &&
    !event.repeat &&
    !event.nativeEvent.isComposing &&
    !(event.metaKey || event.ctrlKey || event.altKey || event.shiftKey)
  );
}

function TerminalPaneFooter({
  display,
  terminal,
  exitRetentionMs,
  onClose,
  onRestart,
}: Pick<TerminalPaneProps, "terminal" | "exitRetentionMs" | "onClose"> & {
  display: TerminalPaneDisplay;
  onRestart?: () => void;
}) {
  const locale = useLocale();
  if (display.exit)
    return (
      <TerminalExitBar
        exit={display.exit}
        onClose={onClose}
        onRestart={onRestart}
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

type TerminalPaneDisplay = ReturnType<typeof useTerminalPaneStatus>;

/**
 * What the connection is doing, on top of the grid and never in its flow: a row above the grid
 * would change its size for a state that lasts a second.
 *
 * The emulator canvas forms its own stacking context, so the layer is explicit.
 */
function TerminalPaneConnection({
  display,
  gap,
}: {
  display: TerminalPaneDisplay;
  gap: TerminalPaneState["gap"];
}) {
  if (display.awaitingFirstFrame) {
    return display.showConnecting ? (
      <div className="pointer-events-none absolute inset-x-0 top-0 z-10">
        <TerminalConnectingLine status={display.status} />
      </div>
    ) : null;
  }
  if (!display.showConnecting && !gap) return null;
  return (
    <div className="pointer-events-none absolute end-3 top-3 z-10 flex max-w-[calc(100%-1.5rem)] flex-col items-end gap-1.5">
      {gap ? <TerminalGapSeam gap={gap} /> : null}
      {display.showConnecting ? <TerminalConnectionMark status={display.status} /> : null}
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
    <div className="absolute end-3 bottom-3 z-10">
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
