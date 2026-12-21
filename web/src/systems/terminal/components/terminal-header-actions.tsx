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
} from "@compozy/ui/icons";

import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
  Separator,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@compozy/ui";

import type { TerminalHeaderProps } from "./terminal-header";

/**
 * At most two trailing actions, set off from the chips by a hairline.
 *
 * Stop and Wait stay available; closing belongs to the OS window chrome.
 * `leadingRule` is set only when chips precede the actions in this row; the
 * OS head draws its own rule between status and actions.
 */
export function TerminalHeaderActions({
  isPipe,
  leadingRule,
  recording,
  onStop,
  onSignal,
  onWait,
  onStartRecording,
  onStopRecording,
}: TerminalHeaderActionsProps) {
  const locale = useLocale();

  if (isPipe) {
    return (
      <TerminalPipeHeaderActions leadingRule={leadingRule} onSignal={onSignal} onWait={onWait} />
    );
  }
  // Stopping the recording is ghost text; danger stays on the rec dot.
  const quietAction =
    recording && onStopRecording ? (
      <Button
        data-testid="terminal-stop-recording"
        onClick={onStopRecording}
        size="sm"
        type="button"
        variant="ghost"
      >
        {m.terminal_stop_recording({}, { locale })}
      </Button>
    ) : onStop ? (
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
    ) : null;
  const start = !recording && onStartRecording;
  if (!quietAction && !start) return null;
  return (
    <>
      {leadingRule ? <TerminalHeaderRule /> : null}
      {start ? (
        <Tooltip>
          <TooltipTrigger
            render={
              <Button
                aria-label={m.terminal_start_recording({}, { locale })}
                data-testid="terminal-start-recording"
                onClick={start}
                size="icon-sm"
                type="button"
                variant="quiet"
              />
            }
          >
            <Circle aria-hidden="true" className="size-3.5" />
          </TooltipTrigger>
          <TooltipContent side="bottom">
            {m.terminal_start_recording({}, { locale })}
          </TooltipContent>
        </Tooltip>
      ) : null}
      {quietAction}
    </>
  );
}

/**
 * Window-level verbs: another terminal, and the journal. They belong to the
 * window rather than to the active terminal, so they trail everything else,
 * behind a rule only when something precedes them in the actions row.
 */
export function TerminalWindowVerbs({
  leadingRule,
  onNewTerminal,
  onNewTerminalIn,
  newTerminalWorktrees = [],
  onViewJournal,
}: Pick<
  TerminalHeaderProps,
  "onNewTerminal" | "onNewTerminalIn" | "newTerminalWorktrees" | "onViewJournal"
> & { leadingRule: boolean }) {
  const locale = useLocale();

  if (!onNewTerminal && !onViewJournal) return null;
  return (
    <>
      {leadingRule ? <TerminalHeaderRule /> : null}
      {onNewTerminal && onNewTerminalIn && newTerminalWorktrees.length > 0 ? (
        <TerminalNewPlaceMenu onNewTerminalIn={onNewTerminalIn} worktrees={newTerminalWorktrees} />
      ) : onNewTerminal ? (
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
      ) : null}
      {onViewJournal ? (
        <Tooltip>
          <TooltipTrigger
            render={
              <Button
                aria-label={m.terminal_journal({}, { locale })}
                data-testid="terminal-journal-toggle"
                onClick={onViewJournal}
                size="icon-sm"
                type="button"
                variant="quiet"
              />
            }
          >
            <ScrollText aria-hidden="true" className="size-3.5" />
          </TooltipTrigger>
          <TooltipContent side="bottom">{m.terminal_journal({}, { locale })}</TooltipContent>
        </Tooltip>
      ) : null}
    </>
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

/** Keeps pipe supervision actions available while window chrome owns close confirmation. */
function TerminalPipeHeaderActions({
  leadingRule,
  onSignal,
  onWait,
}: Pick<TerminalHeaderActionsProps, "leadingRule" | "onSignal" | "onWait">) {
  const locale = useLocale();

  const wait = onWait ? (
    <Button data-testid="terminal-wait" onClick={onWait} size="sm" type="button" variant="ghost">
      {m.terminal_wait({}, { locale })}
    </Button>
  ) : null;
  const overflow = onSignal ? (
    <DropdownMenu>
      <DropdownMenuTrigger
        render={
          <Button
            aria-label={m.terminal_more_actions({}, { locale })}
            data-testid="terminal-pipe-overflow"
            size="icon-sm"
            type="button"
            variant="quiet"
          />
        }
      >
        <Ellipsis aria-hidden="true" className="size-3.5" />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        <DropdownMenuItem data-testid="terminal-signal" onClick={onSignal}>
          {m.terminal_signal({}, { locale })}
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  ) : null;
  if (!wait && !overflow) return null;
  return (
    <>
      {leadingRule ? <TerminalHeaderRule /> : null}
      {wait}
      {overflow}
    </>
  );
}

function TerminalHeaderRule() {
  return <Separator className="h-3.5 self-center" orientation="vertical" />;
}

type TerminalHeaderActionsProps = Pick<
  TerminalHeaderProps,
  "recording" | "onStop" | "onSignal" | "onWait" | "onStartRecording" | "onStopRecording"
> & { isPipe: boolean; leadingRule: boolean };
