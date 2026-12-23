import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/terminal";
import { useLocale } from "@compozy/i18n/react";
import {
  Button,
  cn,
  formatAbsoluteTime,
  formatDuration,
  StateGlyph,
  Time,
  type StateGlyphState,
} from "@compozy/ui";
import { CircleStop } from "@compozy/ui/icons";
import type { ComponentProps } from "react";

import { useSecondClock } from "@/hooks/use-second-clock";

import { sessionTerminalTitle, type SessionTerminal } from "../lib/session-terminals";
import { terminalIndicator } from "../lib/terminal-badge";
import type { TerminalInfo } from "../types";

const TIME_CLASS = "shrink-0 text-micro whitespace-nowrap text-subtle tabular-nums";

// The time gives its place to Stop. A coarse pointer cannot hover, so it shows both.
const TIME_YIELDS_CLASS =
  "transition-opacity duration-fast ease-out motion-reduce:transition-none group-data-[stoppable=true]/terminal-row:group-hover/terminal-row:opacity-0 group-data-[stoppable=true]/terminal-row:group-has-focus-visible/terminal-row:opacity-0 group-data-[stopping=true]/terminal-row:opacity-0 pointer-coarse:opacity-100!";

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
  const folder = terminal.cwd.split(/[\\/]/u).findLast(segment => segment !== "");
  return folder === title ? undefined : folder;
}

function LiveElapsed({ since, className }: { since: string; className?: string }) {
  const locale = useLocale();
  const now = useSecondClock();
  return (
    <time
      className={cn(TIME_CLASS, className)}
      dateTime={since}
      title={formatAbsoluteTime(since, locale)}
    >
      {formatDuration(now - Date.parse(since), { padded: true, locale })}
    </time>
  );
}

/** How long the question waits or the program runs, else the age of the shell or of its exit. */
function TerminalElapsed({ row, className }: { row: SessionTerminal; className?: string }) {
  const { terminal, state, request } = row;
  switch (state) {
    case "input":
      return (
        <LiveElapsed className={className} since={request?.requested_at ?? terminal.created_at} />
      );
    case "running":
      return (
        <LiveElapsed
          className={className}
          since={terminal.foreground?.started_at ?? terminal.created_at}
        />
      );
    case "idle":
    case "exited":
      return (
        <Time
          className={cn(TIME_CLASS, className)}
          iso={terminal.exit?.at ?? terminal.created_at}
          mode="compact"
        />
      );
  }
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
      <TerminalElapsed className={TIME_YIELDS_CLASS} row={row} />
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
  /** Offers Stop on hover and focus. Omit it for a terminal that nobody here can stop. */
  onStop?: () => void;
  stopping?: boolean;
}

/** One terminal in a list. The row opens it, and Stop takes the place of the time. */
export function TerminalListRow({
  row,
  detail,
  current = false,
  onOpen,
  onStop,
  stopping = false,
  className,
  ...props
}: TerminalListRowProps) {
  const locale = useLocale();
  const title = sessionTerminalTitle(row.terminal, locale);
  return (
    <li
      className={cn(
        "group/terminal-row relative flex min-w-0 items-center rounded-md transition-colors duration-fast ease-out hover:bg-surface-2 has-focus-visible:bg-surface-2 motion-reduce:transition-none",
        current && "bg-selected",
        className
      )}
      data-slot="terminal-list-row"
      data-state={row.state}
      data-stoppable={onStop ? "true" : undefined}
      data-stopping={stopping ? "true" : undefined}
      {...props}
    >
      <button
        aria-current={current ? "true" : undefined}
        className={cn(
          "flex min-h-8 min-w-0 flex-1 items-center rounded-md px-2 py-1 text-start outline-none focus-visible:shadow-focus-inset pointer-coarse:min-h-10",
          onStop && "pointer-coarse:pe-10"
        )}
        onClick={onOpen}
        type="button"
      >
        <TerminalListRowLabel detail={detail} row={row} />
      </button>
      {onStop ? (
        <Button
          // Not `disabled`: the keyboard keeps its place in the list while the stop settles.
          aria-disabled={stopping}
          aria-label={
            stopping
              ? m.terminal_stopping_title({ title }, { locale })
              : m.terminal_stop_title({ title }, { locale })
          }
          className={cn(
            "absolute inset-y-0 end-1 my-auto text-muted-foreground transition-opacity duration-fast ease-out motion-reduce:transition-none",
            !stopping &&
              "opacity-0 group-hover/terminal-row:opacity-100 group-has-focus-visible/terminal-row:opacity-100 pointer-coarse:opacity-100"
          )}
          onClick={() => {
            if (!stopping) onStop();
          }}
          size="icon-xs"
          type="button"
          variant="ghost"
        >
          {stopping ? (
            <StateGlyph size="sm" state="running" />
          ) : (
            <CircleStop aria-hidden="true" className="size-3.5" />
          )}
        </Button>
      ) : null}
    </li>
  );
}
