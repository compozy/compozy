import * as m from "@compozy/i18n/messages/terminal";
import { useLocale } from "@compozy/i18n/react";
import {
  Circle,
  CircleStop,
  Ellipsis,
  FolderGit2,
  GitBranch,
  Plus,
  ScrollText,
  Zap,
} from "@compozy/ui/icons";

import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
  TopbarAction,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@compozy/ui";

import type { TerminalHeaderProps } from "./terminal-header";

type TerminalHeaderActionsProps = Pick<
  TerminalHeaderProps,
  | "recording"
  | "onStop"
  | "onSignal"
  | "onWait"
  | "onStartRecording"
  | "onStopRecording"
  | "onNewTerminal"
  | "onNewTerminalIn"
  | "newTerminalWorktrees"
  | "onViewJournal"
>;

/**
 * Two actions and one menu.
 *
 * The first action is what this terminal needs now: stop the recording, wait for the command, or
 * stop the process. The second opens another terminal. Everything else lives in the menu, and
 * closing belongs to the OS window chrome.
 */
export function TerminalHeaderActions({
  recording,
  onStop,
  onSignal,
  onWait,
  onStartRecording,
  onStopRecording,
  onNewTerminal,
  onNewTerminalIn,
  newTerminalWorktrees = [],
  onViewJournal,
}: TerminalHeaderActionsProps) {
  const stopsRecording = Boolean(recording && onStopRecording);
  return (
    <>
      <TerminalLeadAction
        onStop={onStop}
        onStopRecording={stopsRecording ? onStopRecording : undefined}
        onWait={onWait}
      />
      {onNewTerminal && onNewTerminalIn && newTerminalWorktrees.length > 0 ? (
        <TerminalNewPlaceMenu onNewTerminalIn={onNewTerminalIn} worktrees={newTerminalWorktrees} />
      ) : onNewTerminal ? (
        <TerminalNewAction onNewTerminal={onNewTerminal} />
      ) : null}
      <TerminalMoreMenu
        onSignal={onSignal}
        onStartRecording={recording ? undefined : onStartRecording}
        onStop={stopsRecording ? onStop : undefined}
        onViewJournal={onViewJournal}
      />
    </>
  );
}

function TerminalLeadAction({
  onStop,
  onStopRecording,
  onWait,
}: Pick<TerminalHeaderActionsProps, "onStop" | "onStopRecording" | "onWait">) {
  const locale = useLocale();

  if (onWait) {
    return (
      <Button data-testid="terminal-wait" onClick={onWait} size="sm" type="button" variant="ghost">
        {m.terminal_wait({}, { locale })}
      </Button>
    );
  }
  // Stopping the recording is ghost text; danger stays on the rec dot. The glyph replaces the text
  // in a narrow head only.
  if (onStopRecording) {
    return (
      <TopbarAction
        data-testid="terminal-stop-recording"
        icon={<CircleStop aria-hidden="true" className="hidden @max-md/topbar:block" />}
        label={m.terminal_stop_recording({}, { locale })}
        onClick={onStopRecording}
        type="button"
        variant="ghost"
      />
    );
  }
  if (!onStop) return null;
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <Button
            aria-label={m.terminal_stop({}, { locale })}
            data-testid="terminal-stop"
            onClick={onStop}
            size="icon-sm"
            type="button"
            variant="quiet"
          />
        }
      >
        <CircleStop aria-hidden="true" className="size-3.5" />
      </TooltipTrigger>
      <TooltipContent side="bottom">{m.terminal_stop({}, { locale })}</TooltipContent>
    </Tooltip>
  );
}

function TerminalNewAction({ onNewTerminal }: { onNewTerminal: () => void }) {
  const locale = useLocale();

  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <Button
            aria-label={m.terminal_new_terminal({}, { locale })}
            data-testid="terminal-new"
            onClick={onNewTerminal}
            size="icon-sm"
            type="button"
            variant="quiet"
          />
        }
      >
        <Plus aria-hidden="true" className="size-3.5" />
      </TooltipTrigger>
      <TooltipContent side="bottom">{m.terminal_new_terminal({}, { locale })}</TooltipContent>
    </Tooltip>
  );
}

/**
 * New in a project with worktrees: a menu of start places, the project root
 * first, the same choice the Files root picker offers.
 */
function TerminalNewPlaceMenu({
  onNewTerminalIn,
  worktrees,
}: {
  onNewTerminalIn: (worktreeId: string | null) => void;
  worktrees: NonNullable<TerminalHeaderProps["newTerminalWorktrees"]>;
}) {
  const locale = useLocale();

  return (
    <DropdownMenu>
      <Tooltip>
        <TooltipTrigger
          render={
            <DropdownMenuTrigger
              render={
                <Button
                  aria-label={m.terminal_new_terminal({}, { locale })}
                  data-testid="terminal-new"
                  size="icon-sm"
                  type="button"
                  variant="quiet"
                />
              }
            />
          }
        >
          <Plus aria-hidden="true" className="size-3.5" />
        </TooltipTrigger>
        <TooltipContent side="bottom">{m.terminal_new_terminal({}, { locale })}</TooltipContent>
      </Tooltip>
      <DropdownMenuContent align="end" className="min-w-56">
        <DropdownMenuItem data-testid="terminal-new-root" onClick={() => onNewTerminalIn(null)}>
          <FolderGit2 aria-hidden="true" />
          <span className="truncate">{m.terminal_project_root({}, { locale })}</span>
        </DropdownMenuItem>
        <DropdownMenuSeparator />
        {worktrees.map(worktree => (
          <DropdownMenuItem
            data-testid={`terminal-new-worktree-${worktree.id}`}
            key={worktree.id}
            onClick={() => onNewTerminalIn(worktree.id)}
          >
            <GitBranch aria-hidden="true" />
            <span className="min-w-0 whitespace-normal wrap-anywhere">{worktree.label}</span>
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

/** What a person needs now and then: record, signal, stop during a recording, and the journal. */
function TerminalMoreMenu({
  onSignal,
  onStartRecording,
  onStop,
  onViewJournal,
}: Pick<TerminalHeaderActionsProps, "onSignal" | "onStartRecording" | "onStop" | "onViewJournal">) {
  const locale = useLocale();
  const label = m.terminal_more_actions({}, { locale });

  if (!onSignal && !onStartRecording && !onStop && !onViewJournal) return null;
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        render={
          <Button
            aria-label={label}
            data-testid="terminal-more"
            size="icon-sm"
            type="button"
            variant="quiet"
          />
        }
      >
        <Ellipsis aria-hidden="true" className="size-3.5" />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        {onStartRecording ? (
          <DropdownMenuItem data-testid="terminal-start-recording" onClick={onStartRecording}>
            <Circle aria-hidden="true" />
            {m.terminal_start_recording({}, { locale })}
          </DropdownMenuItem>
        ) : null}
        {onStop ? (
          <DropdownMenuItem data-testid="terminal-stop" onClick={onStop}>
            <CircleStop aria-hidden="true" />
            {m.terminal_stop({}, { locale })}
          </DropdownMenuItem>
        ) : null}
        {onSignal ? (
          <DropdownMenuItem data-testid="terminal-signal" onClick={onSignal}>
            <Zap aria-hidden="true" />
            {m.terminal_signal({}, { locale })}
          </DropdownMenuItem>
        ) : null}
        {onViewJournal ? (
          <DropdownMenuItem data-testid="terminal-journal-toggle" onClick={onViewJournal}>
            <ScrollText aria-hidden="true" />
            {m.terminal_journal({}, { locale })}
          </DropdownMenuItem>
        ) : null}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
