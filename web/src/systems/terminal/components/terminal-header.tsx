import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/terminal";
import { useLocale } from "@compozy/i18n/react";
import { Eye, FileText, GitBranch, TerminalSquare } from "@compozy/ui/icons";

import { Pill, StateGlyph, useTopbarSlot } from "@compozy/ui";

import {
  terminalHeadTitle,
  terminalIndicator,
  terminalProgram,
  terminalTabLabel,
} from "../lib/terminal-badge";
import type { TerminalActivity } from "../lib/terminal-contract-schema";
import type {
  TerminalDirectoryActions,
  TerminalNewWorktree,
  TerminalOwnerSession,
} from "../lib/terminal-window-actions";
import type { TerminalInfo } from "../types";
import { TerminalHeaderActions } from "./terminal-header-actions";
import { TerminalActivityStatus, TerminalDirectoryMenu } from "./terminal-identity";
import { TerminalOwnerChip } from "./terminal-owner-chip";

export interface TerminalRecordingState {
  /** Elapsed capture time, already formatted as `m:ss`. */
  elapsed: string;
}

export interface TerminalHeaderProps {
  terminal: TerminalInfo;
  activity?: TerminalActivity;
  directory?: TerminalDirectoryActions;
  /** The session whose agent opened the terminal. Omit for a person's own terminal. */
  owner?: TerminalOwnerSession;
  /** The head has room for the owner or the folder, not for both. */
  narrow?: boolean;
  needsInput?: boolean;
  onFocusRequest?: () => void;
  unreadBell?: boolean;
  recording?: TerminalRecordingState | null;
  /** How many terminals this project has, for the cap trail. */
  terminalCount?: number;
  /** The per-project cap, from `[terminal].max_per_workspace`. */
  limit?: number;
  onStop?: () => void;
  onSignal?: () => void;
  onWait?: () => void;
  onStartRecording?: () => void;
  onStopRecording?: () => void;
  /** The worktree this terminal runs in, by name; omitted for the project root. */
  worktree?: string;
  /** Opens another terminal. */
  onNewTerminal?: () => void;
  /** Opens another terminal in a worktree, or in the project root for `null`. */
  onNewTerminalIn?: (worktreeId: string | null) => void;
  /** The project's ready worktrees. With one or more, New opens a menu of start places. */
  newTerminalWorktrees?: readonly TerminalNewWorktree[];
  /** Reveals the journal overlay. */
  onViewJournal?: () => void;
  /** Optional provenance chip (e.g. remote `ComputerChip`) placed in the status zone. */
  statusExtra?: React.ReactNode;
  /**
   * When true, identity and ≤2 actions publish into the OS window head
   * instead of drawing a second identity row under the deck.
   */
  hostChrome?: boolean;
}

function terminalCapCount(
  terminalCount: number | undefined,
  limit: number | undefined,
  locale: Locale
) {
  if (terminalCount === undefined || limit === undefined || terminalCount < limit || limit <= 0) {
    return null;
  }
  return (
    <span data-testid="terminal-cap-count">
      {terminalCount} {m.terminal_of({}, { locale })} {limit}
    </span>
  );
}

/** The head's status chips: worktree, recording, read-only log, and shared viewers. */
function TerminalHeaderStatus({
  worktree,
  isPipe,
  recording,
  showViewers,
  viewers,
}: {
  worktree: string | undefined;
  isPipe: boolean;
  recording: TerminalRecordingState | null | undefined;
  showViewers: boolean;
  viewers: number;
}) {
  const locale = useLocale();

  return (
    <>
      {worktree ? (
        <Pill
          aria-label={m.terminal_worktree_worktree({ worktree }, { locale })}
          data-testid="terminal-worktree-chip"
          form="plain"
          size="sm"
          tone="neutral"
        >
          <GitBranch aria-hidden="true" className="size-3" />
          <span className="max-w-40 truncate">{worktree}</span>
        </Pill>
      ) : null}
      {recording ? (
        <Pill data-testid="terminal-recording-chip" form="plain" size="sm" tone="neutral">
          <Pill.Dot pulse tone="destructive" />
          {m.terminal_recording({}, { locale })} {recording.elapsed}
        </Pill>
      ) : null}
      {isPipe ? (
        <Pill data-testid="terminal-pipe-chip" form="plain" size="sm" tone="neutral">
          <Pill.Dot />
          {m.terminal_read_only_log({}, { locale })}
        </Pill>
      ) : null}
      {showViewers ? (
        <Pill
          aria-label={`${viewers} ${viewers === 1 ? m.terminal_viewer({}, { locale }) : m.terminal_viewers({}, { locale })}`}
          data-testid="terminal-viewers"
          form="plain"
          mono
          size="sm"
          tone="neutral"
        >
          <Eye aria-hidden="true" className="size-3" />
          {viewers}
        </Pill>
      ) : null}
    </>
  );
}

function TerminalIdentityIcon({ isPipe }: { isPipe: boolean }) {
  const Icon = isPipe ? FileText : TerminalSquare;
  return <Icon aria-hidden="true" className="size-3.5 text-muted-foreground" />;
}

/**
 * The terminal's identity row: what runs, where, and its state.
 *
 * The name is stated once and at most two actions trail it — the head is where
 * a person orients, not where every verb lives.
 */
export function TerminalHeader({
  terminal,
  activity,
  directory,
  owner,
  narrow = false,
  needsInput = false,
  onFocusRequest,
  unreadBell = false,
  recording,
  terminalCount,
  limit,
  onStop,
  onSignal,
  onWait,
  onStartRecording,
  onStopRecording,
  worktree,
  onNewTerminal,
  onNewTerminalIn,
  newTerminalWorktrees,
  onViewJournal,
  statusExtra,
  hostChrome = false,
}: TerminalHeaderProps) {
  const locale = useLocale();

  const isPipe = terminal.mode === "pipe";
  const showViewers = !isPipe && terminal.viewers > 1;
  const indicator = terminalIndicator(terminal, activity, needsInput, unreadBell, locale);
  const liveIndicator = indicator?.kind === "exit" ? undefined : indicator;
  const program = terminalProgram(terminal, activity);
  const title = terminalHeadTitle(terminal, program, locale);
  const showDirectory = Boolean(directory?.cwd) && !(owner && narrow);
  const context =
    owner || showDirectory ? (
      <span className="flex min-w-0 items-center gap-0.5">
        {owner ? <TerminalOwnerChip owner={owner} /> : null}
        {directory && showDirectory ? <TerminalDirectoryMenu directory={directory} /> : null}
      </span>
    ) : undefined;
  const hasStatus = Boolean(recording) || isPipe || showViewers || Boolean(worktree);
  // The raw terminal id lives in the journal detail; the head only shows the cap count.
  const identityCount = terminalCapCount(terminalCount, limit, locale) ?? undefined;
  const actions = (
    <TerminalHeaderActions
      newTerminalWorktrees={newTerminalWorktrees}
      onNewTerminal={onNewTerminal}
      onNewTerminalIn={onNewTerminalIn}
      onSignal={onSignal}
      onStartRecording={onStartRecording}
      onStop={onStop}
      onStopRecording={onStopRecording}
      onViewJournal={onViewJournal}
      onWait={onWait}
      recording={recording}
    />
  );
  const status =
    hasStatus || statusExtra || liveIndicator ? (
      <>
        {statusExtra}
        {hasStatus ? (
          <TerminalHeaderStatus
            isPipe={isPipe}
            worktree={worktree}
            recording={recording}
            showViewers={showViewers}
            viewers={terminal.viewers}
          />
        ) : null}
        {liveIndicator ? (
          <TerminalActivityStatus
            indicator={liveIndicator}
            named={title === program}
            onFocusRequest={onFocusRequest}
          />
        ) : null}
      </>
    ) : null;
  useTopbarSlot(
    hostChrome
      ? {
          ...(indicator?.kind === "exit"
            ? {
                glyph: <StateGlyph size="sm" state={indicator.state} label={indicator.label} />,
                glyphPresentation: "state" as const,
              }
            : {}),
          crumb: title,
          tabLabel: terminalTabLabel(terminal, indicator, directory?.label, locale),
          tabSignal: indicator,
          context,
          count: identityCount,
          status,
          actions,
          actionsDivider: false,
        }
      : null
  );
  if (hostChrome) return null;
  return (
    <header
      className="flex min-h-window-head flex-none flex-wrap items-center gap-x-2.5 gap-y-1 border-b border-line bg-canvas px-3 py-1.5"
      data-testid="terminal-header"
    >
      <span className="flex min-w-0 items-center gap-2">
        <TerminalIdentityIcon isPipe={isPipe} />
        <span className="truncate font-medium text-fg text-heading tracking-tight">{title}</span>
        {identityCount}
      </span>
      {context}
      <span aria-hidden="true" className="min-w-2 flex-1" />
      <div className="ms-auto flex min-w-0 max-w-full flex-wrap items-center justify-end gap-2">
        {status}
        {actions}
      </div>
    </header>
  );
}
