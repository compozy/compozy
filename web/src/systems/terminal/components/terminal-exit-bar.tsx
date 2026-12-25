import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/terminal";
import { useLocale } from "@compozy/i18n/react";
import { RotateCw, Scaling } from "@compozy/ui/icons";

import {
  Button,
  cn,
  formatDuration,
  StateGlyph,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@compozy/ui";

import { TerminalErrorHandoff } from "./terminal-error-handoff";
import { terminalExitCopy } from "../lib/terminal-copy";
import { terminalExitState } from "../lib/terminal-badge";
import { TERMINAL_ENTER_CLASS } from "../lib/terminal-motion";
import type { TerminalExitNotice, TerminalInfo } from "../types";

export interface TerminalExitBarProps {
  exit: TerminalExitNotice;
  terminal: TerminalInfo;
  /** How long the screen stays readable, already phrased. */
  retentionNote?: string;
  /** Opens a fresh shell in this window. Enter on the grid does the same. */
  onRestart?: () => void;
  /** Closes the window. The process is already gone. */
  onClose?: () => void;
}

/** How long the terminal lived, when the daemon recorded both ends. */
function terminalLifetime(terminal: TerminalInfo): string | undefined {
  const span = Date.parse(terminal.exit?.at ?? "") - Date.parse(terminal.created_at);
  return Number.isFinite(span) && span > 0 ? formatDuration(span) : undefined;
}

/**
 * How the run ended and what comes next, on one line under the grid.
 *
 * It sits on the window's own ground, so it reads as the window speaking and not as output. Only
 * zero earns colour: a non-zero code is information, not an emergency, and a cause the daemon
 * could not verify renders as unknown rather than as an invented code.
 */
export function TerminalExitBar({
  exit,
  terminal,
  retentionNote,
  onRestart,
  onClose,
}: TerminalExitBarProps) {
  const locale = useLocale();

  const copy = terminalExitCopy(exit, locale);
  const facts = [copy.code, terminalLifetime(terminal)].filter(Boolean).join(" · ");
  const note = copy.note ?? retentionNote;
  return (
    <div
      className={cn(
        "@container/exit flex min-h-10 flex-none flex-wrap items-center gap-x-2.5 gap-y-1 border-t border-line bg-canvas px-3 py-1.5 text-small-body text-subtle",
        TERMINAL_ENTER_CLASS
      )}
      data-testid="terminal-exit-bar"
      role="status"
    >
      <span className="flex shrink-0 items-center gap-2 font-medium text-fg">
        <StateGlyph size="sm" state={terminalExitState(exit)} />
        {copy.label}
      </span>
      <span className="shrink-0 font-mono text-mono-id tabular-nums">{facts}</span>
      {note ? (
        <span className="min-w-0 truncate text-faint @max-[560px]/exit:hidden" title={note}>
          {note}
        </span>
      ) : null}
      <span className="ms-auto flex max-w-full min-w-0 flex-wrap items-center justify-end gap-1.5">
        <TerminalErrorHandoff
          code={exit.code}
          profile={terminal.profile_name}
          terminalId={terminal.id}
          command={terminal.shell}
        />
        {onRestart ? <RestartButton locale={locale} onRestart={onRestart} /> : null}
        {onClose ? (
          <Button
            data-testid="terminal-exit-close"
            onClick={onClose}
            size="sm"
            type="button"
            variant="ghost"
          >
            {m.terminal_close_ended({}, { locale })}
          </Button>
        ) : null}
      </span>
    </div>
  );
}

function RestartButton({ locale, onRestart }: { locale: Locale; onRestart: () => void }) {
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <Button
            aria-keyshortcuts="Enter"
            kbd="⏎"
            onClick={onRestart}
            size="sm"
            type="button"
            variant="secondary"
          />
        }
      >
        <RotateCw aria-hidden="true" />
        {m.terminal_restart_shell({}, { locale })}
      </TooltipTrigger>
      <TooltipContent>{m.terminal_restart_shell_description({}, { locale })}</TooltipContent>
    </Tooltip>
  );
}

export interface TerminalSizeVoteBarProps {
  cols: number;
  rows: number;
}

/**
 * Why the grid is the size it is, said only while it can surprise.
 *
 * The daemon sizes a shared terminal to the smallest window among people who
 * can type, so with several viewers the number on screen is frequently not the
 * one this window proposed. The bar renders machine truth demoted to micro
 * mono — the daemon never names whose window won, so neither does this line.
 */
export function TerminalSizeVoteBar({ cols, rows }: TerminalSizeVoteBarProps) {
  const locale = useLocale();
  const reason = m.terminal_sized_to_the_smallest_window_that_can_type({}, { locale });
  const size = `${cols}×${rows}`;

  return (
    <div
      className={cn(
        "flex min-h-7 flex-none items-center gap-1.5 border-t border-line bg-canvas px-3 font-mono text-micro text-subtle",
        TERMINAL_ENTER_CLASS
      )}
      data-testid="terminal-size-vote"
      title={`${reason} ${size}`}
    >
      <Scaling aria-hidden="true" className="size-3 shrink-0" />
      {/* The size is the fact, so a narrow pane cuts the reason. */}
      <span className="min-w-0 truncate">{reason}</span> <span className="shrink-0">{size}</span>
    </div>
  );
}
