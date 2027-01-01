import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/terminal";
import { useLocale } from "@compozy/i18n/react";
import {
  Button,
  cn,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
  formatAbsoluteTime,
  formatDuration,
  StateGlyph,
  Time,
  type StateGlyphState,
} from "@compozy/ui";
import { Ellipsis } from "@compozy/ui/icons";
import type { ComponentProps } from "react";

import { useSecondClock } from "@/hooks/use-second-clock";

import { useTerminalMoment } from "../hooks/use-terminal-moment";
import {
  sessionTerminalTitle,
  terminalEndTime,
  terminalFolderName,
  type SessionTerminal,
} from "../lib/session-terminals";
import { terminalIndicator } from "../lib/terminal-badge";
import { terminalRunAgainLabel } from "../lib/terminal-ended";
import { terminalListMoment } from "../lib/terminal-moment";
import type { TerminalInfo } from "../types";

const TIME_CLASS = "shrink-0 text-micro whitespace-nowrap text-subtle tabular-nums";

function terminalMark(
  { terminal, state }: SessionTerminal,
  locale: Locale
): { glyph: StateGlyphState; label: string } {
  switch (state) {
    case "input":
      return { glyph: "attention", label: m.terminal_activity_input({}, { locale }) };
    case "running":
      return { glyph: "running", label: m.terminal_activity_running({}, { locale }) };
    case "idle":
      return { glyph: "idle", label: m.terminal_state_idle({}, { locale }) };
    case "exited": {
      const exit = terminalIndicator(terminal, undefined, false, false, locale);
      return {
        glyph: exit?.state ?? "idle",
        label: exit?.label ?? m.terminal_ended({}, { locale }),
      };
    }
  }
}

/** The name of the folder, unless the title already says it. */
function terminalFolder(terminal: TerminalInfo, title: string): string | undefined {
  const folder = terminalFolderName(terminal);
  return folder === title ? undefined : folder;
}

function LiveElapsed({ since }: { since: string }) {
  const locale = useLocale();
  const now = useSecondClock();
  return (
    <time className={TIME_CLASS} dateTime={since} title={formatAbsoluteTime(since, locale)}>
      {formatDuration(now - Date.parse(since), { padded: true, locale })}
    </time>
  );
}

/** How long the question waits or the program runs, else the age of the shell or of its exit. */
function TerminalElapsed({ row }: { row: SessionTerminal }) {
  const { terminal, state, request } = row;
  switch (state) {
    case "input":
      return <LiveElapsed since={request?.requested_at ?? terminal.created_at} />;
    case "running":
      return <LiveElapsed since={terminal.foreground?.started_at ?? terminal.created_at} />;
    case "idle":
    case "exited":
      return (
        <Time
          className={TIME_CLASS}
          iso={terminal.exit?.at ?? terminal.created_at}
          mode="compact"
        />
      );
  }
}

/** When the terminal ended: the time today, and the date on a later day. */
function TerminalEndTime({ terminal }: { terminal: TerminalInfo }) {
  const locale = useLocale();
  const at = terminalEndTime(terminal);
  const text = useTerminalMoment(at, terminalListMoment);
  return (
    <time className={TIME_CLASS} dateTime={at} title={formatAbsoluteTime(at, locale)}>
      {text}
    </time>
  );
}

export interface TerminalListRowLabelProps extends Omit<ComponentProps<"span">, "children"> {
  row: SessionTerminal;
  /** Where the terminal belongs, such as an agent's name. Its folder when omitted. */
  detail?: string;
}

/**
 * State, title, place and time of one terminal on one line. It holds no control, so a list row, a
 * command item and a menu item can each carry it.
 */
export function TerminalListRowLabel({
  row,
  detail,
  className,
  ...props
}: TerminalListRowLabelProps) {
  const locale = useLocale();
  const mark = terminalMark(row, locale);
  const title = sessionTerminalTitle(row.terminal, locale);
  const place = detail ?? terminalFolder(row.terminal, title);
  return (
    <span
      className={cn("flex min-w-0 flex-1 items-center gap-2", className)}
      data-slot="terminal-list-row-label"
      data-state={row.state}
      {...props}
    >
      <StateGlyph label={mark.label} size="sm" state={mark.glyph} />
      <span className="flex min-w-0 flex-1 items-baseline gap-2">
        <bdi
          className={cn(
            "min-w-0 truncate text-small-body font-medium",
            row.state === "exited" ? "text-fg-2" : "text-fg-strong"
          )}
        >
          {title}
        </bdi>
        {place ? (
          <bdi className="min-w-0 flex-1 truncate text-micro text-muted-foreground">{place}</bdi>
        ) : null}
      </span>
      <TerminalElapsed row={row} />
    </span>
  );
}

export interface TerminalListRowProps extends Omit<ComponentProps<"li">, "children"> {
  row: SessionTerminal;
  /** Where the terminal belongs, such as an agent's name. Its folder when omitted. */
  detail?: string;
  /** The terminal is on screen. */
  current?: boolean;
  onOpen: () => void;
  /** Omit an action that nobody here can take. */
  onStop?: () => void;
  onRunAgain?: () => void;
  onRemove?: () => void;
  stopping?: boolean;
  /** The command starts again, and the catalog does not show its new run yet. */
  starting?: boolean;
}

/** One terminal in a list, on two lines. The row opens it, and its menu has the other actions. */
export function TerminalListRow({
  row,
  detail,
  current = false,
  onOpen,
  onStop,
  onRunAgain,
  onRemove,
  stopping = false,
  starting = false,
  className,
  ...props
}: TerminalListRowProps) {
  const locale = useLocale();
  const { terminal, state } = row;
  const ended = state === "exited";
  const title = sessionTerminalTitle(terminal, locale);
  const stateMark = terminalMark(row, locale);
  const mark = starting
    ? { glyph: "running" as const, label: m.terminal_starting_again({}, { locale }) }
    : stateMark;
  const place = detail ?? terminalFolder(terminal, title);
  const status = starting
    ? mark.label
    : stopping
      ? m.terminal_stopping({}, { locale })
      : ended
        ? [mark.label, detail].filter(Boolean).join(" · ")
        : (place ?? mark.label);
  const endAction = ended ? onRemove : onStop;
  return (
    <li
      className={cn(
        "flex min-w-0 items-center rounded-md pe-1 transition-colors duration-fast ease-out hover:bg-surface-2 has-focus-visible:bg-surface-2 motion-reduce:transition-none",
        current && "bg-selected",
        className
      )}
      data-slot="terminal-list-row"
      data-state={state}
      {...props}
    >
      <button
        aria-current={current ? "true" : undefined}
        className="flex min-h-11 min-w-0 flex-1 items-center gap-2.5 rounded-md px-2 py-1.5 text-start outline-none focus-visible:shadow-focus-inset"
        onClick={onOpen}
        type="button"
      >
        <StateGlyph label={mark.label} size="sm" state={mark.glyph} />
        <span className="flex min-w-0 flex-1 flex-col">
          <bdi className="truncate text-small-body font-medium text-fg-strong">{title}</bdi>
          <bdi className="truncate text-meta text-muted-foreground">{status}</bdi>
        </span>
        {ended ? <TerminalEndTime terminal={terminal} /> : <TerminalElapsed row={row} />}
      </button>
      {endAction || onRunAgain ? (
        <DropdownMenu>
          <DropdownMenuTrigger
            render={
              <Button
                aria-label={m.terminal_options_for({ title }, { locale })}
                className="text-muted-foreground"
                size="icon-xs"
                type="button"
                variant="ghost"
              />
            }
          >
            <Ellipsis aria-hidden="true" className="size-3.5" />
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end" className="min-w-60">
            {onRunAgain ? (
              <DropdownMenuItem disabled={starting} onClick={onRunAgain}>
                {terminal.ended
                  ? terminalRunAgainLabel(terminal.ended, locale)
                  : m.terminal_run_again({}, { locale })}
              </DropdownMenuItem>
            ) : null}
            <DropdownMenuItem onClick={onOpen}>
              {ended
                ? m.terminal_open_output({}, { locale })
                : m.terminal_open_terminal({}, { locale })}
            </DropdownMenuItem>
            {endAction ? (
              <>
                <DropdownMenuSeparator />
                <DropdownMenuItem disabled={stopping || starting} onClick={endAction}>
                  {ended
                    ? m.terminal_remove_from_the_list({}, { locale })
                    : m.terminal_stop({}, { locale })}
                </DropdownMenuItem>
              </>
            ) : null}
          </DropdownMenuContent>
        </DropdownMenu>
      ) : null}
    </li>
  );
}
