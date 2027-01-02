import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/terminal";
import { useLocale } from "@compozy/i18n/react";
import {
  Button,
  cn,
  DropdownMenu,
  DropdownMenuCheckboxItem,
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
import { terminalEndedMark, terminalRunAgainLabel } from "../lib/terminal-ended";
import { terminalListMoment } from "../lib/terminal-moment";
import { terminalRestartMark, terminalStartsAgainNow } from "../lib/terminal-relaunch";
import type { TerminalInfo } from "../types";

const TIME_CLASS = "shrink-0 text-micro whitespace-nowrap text-subtle tabular-nums";

function terminalMark(
  { terminal, state }: SessionTerminal,
  locale: Locale
): { glyph: StateGlyphState; label: string; line?: string } {
  switch (state) {
    case "input":
      return { glyph: "attention", label: m.terminal_activity_input({}, { locale }) };
    case "running":
      return { glyph: "running", label: m.terminal_activity_running({}, { locale }) };
    case "idle":
      return { glyph: "idle", label: m.terminal_state_idle({}, { locale }) };
    case "exited": {
      const { ended, relaunch } = terminal;
      if (ended) return terminalEndedMark({ ended, relaunch }, locale);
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
  /** Turns the automatic start of a marked command on or off. */
  onRestartableChange?: (restartable: boolean) => void;
  stopping?: boolean;
  /** The command starts again, and the catalog does not show its new run yet. */
  starting?: boolean;
}

/** The second line: what happens now, else why it ended, else where it is. */
function terminalStatusLine(
  row: SessionTerminal,
  { detail, stopping, title }: { detail?: string; stopping: boolean; title: string },
  locale: Locale
): string {
  if (stopping) return m.terminal_stopping({}, { locale });
  const { label, line = label } = terminalMark(row, locale);
  if (row.state === "exited") return [line, detail].filter(Boolean).join(" · ");
  const mark = terminalRestartMark(row.terminal);
  if (mark) {
    const next =
      mark === "on"
        ? m.terminal_starts_again_after_restart({}, { locale })
        : m.terminal_ends_at_next_restart({}, { locale });
    return [next, detail].filter(Boolean).join(" · ");
  }
  return detail ?? terminalFolder(row.terminal, title) ?? label;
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
  onRestartableChange,
  stopping = false,
  starting: requested = false,
  className,
  ...props
}: TerminalListRowProps) {
  const locale = useLocale();
  const { terminal, state } = row;
  const title = sessionTerminalTitle(terminal, locale);
  const starting = requested || terminalStartsAgainNow(terminal);
  const startingLabel = m.terminal_starting_again({}, { locale });
  const mark = starting
    ? { glyph: "running" as const, label: startingLabel }
    : terminalMark(row, locale);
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
          <bdi className="truncate text-meta text-muted-foreground">
            {starting
              ? startingLabel
              : terminalStatusLine(row, { detail, stopping, title }, locale)}
          </bdi>
        </span>
        {state === "exited" ? (
          <TerminalEndTime terminal={terminal} />
        ) : (
          <TerminalElapsed row={row} />
        )}
      </button>
      <TerminalListRowMenu
        busy={starting || stopping}
        onEnd={state === "exited" ? onRemove : onStop}
        onOpen={onOpen}
        onRestartableChange={onRestartableChange}
        onRunAgain={onRunAgain}
        row={row}
        title={title}
      />
    </li>
  );
}

/** The actions of one row. Open alone needs no menu, because the row itself opens the terminal. */
function TerminalListRowMenu({
  row: { terminal, state },
  title,
  busy,
  onOpen,
  onRunAgain,
  onRestartableChange,
  onEnd,
}: {
  row: SessionTerminal;
  title: string;
  busy: boolean;
  onOpen: () => void;
  onRunAgain?: () => void;
  onRestartableChange?: (restartable: boolean) => void;
  /** Stops a live terminal, or removes one that ended. */
  onEnd?: () => void;
}) {
  const locale = useLocale();
  const restartMark = onRestartableChange ? terminalRestartMark(terminal) : null;
  if (!onEnd && !onRunAgain && !restartMark) return null;
  const ended = state === "exited";
  return (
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
        {onRunAgain && terminal.ended ? (
          <DropdownMenuItem disabled={busy} onClick={onRunAgain}>
            {terminalRunAgainLabel(terminal.ended, locale)}
          </DropdownMenuItem>
        ) : null}
        <DropdownMenuItem onClick={onOpen}>
          {ended
            ? m.terminal_open_output({}, { locale })
            : m.terminal_open_terminal({}, { locale })}
        </DropdownMenuItem>
        {restartMark ? (
          <DropdownMenuCheckboxItem
            checked={restartMark === "on"}
            onCheckedChange={onRestartableChange}
          >
            {m.terminal_start_again_after_restart({}, { locale })}
          </DropdownMenuCheckboxItem>
        ) : null}
        {onEnd ? (
          <>
            <DropdownMenuSeparator />
            <DropdownMenuItem disabled={busy} onClick={onEnd}>
              {ended
                ? m.terminal_remove_from_the_list({}, { locale })
                : m.terminal_stop({}, { locale })}
            </DropdownMenuItem>
          </>
        ) : null}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
