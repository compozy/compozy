import * as m from "@compozy/i18n/messages/session_work";
import { useLocale } from "@compozy/i18n/react";
import {
  Button,
  cn,
  Popover,
  PopoverContent,
  PopoverTrigger,
  StateGlyph,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@compozy/ui";
import { SquareTerminal } from "@compozy/ui/icons";
import type { ReactNode } from "react";

import {
  sessionTerminalCount,
  sessionTerminalLines,
  sessionTerminalsOpen,
  type SessionTerminalSummary,
} from "../lib/session-terminal-summary";

export interface SessionTerminalButtonProps {
  summary: SessionTerminalSummary;
  /** A terminal of the session is on screen beside it. */
  shown: boolean;
  /** The effective keymap chord, for the tooltip. */
  shortcut?: string;
  /** A click opens the list. Without it, a click runs `onToggle`. */
  opensList: boolean;
  listOpen: boolean;
  onListOpenChange: (open: boolean) => void;
  onToggle: () => void;
  /** The list of terminals. */
  children: ReactNode;
}

/** The session header's Terminal button: an icon, the number of live terminals and one mark. */
export function SessionTerminalButton({
  summary,
  shown,
  shortcut,
  opensList,
  listOpen,
  onListOpenChange,
  onToggle,
  children,
}: SessionTerminalButtonProps) {
  const locale = useLocale();
  const { mark, unavailable } = summary;
  const name = m.session_work_terminal_name({}, { locale });
  const count = sessionTerminalCount(summary, locale);
  const open = sessionTerminalsOpen(summary, locale);
  const lines = sessionTerminalLines(summary, locale);
  const popup = opensList || listOpen;
  return (
    <Popover
      open={listOpen}
      onOpenChange={next => {
        if (next && !opensList) onToggle();
        else onListOpenChange(next);
      }}
    >
      <Tooltip disabled={listOpen}>
        <TooltipTrigger
          render={
            <PopoverTrigger
              render={
                <Button
                  type="button"
                  variant="quiet"
                  size={count || mark || unavailable ? "sm" : "icon-sm"}
                  aria-expanded={popup ? listOpen : undefined}
                  aria-haspopup={popup ? "dialog" : undefined}
                  aria-label={[name, open, ...lines].filter(Boolean).join(", ")}
                  aria-pressed={shown}
                  className={cn("shrink-0", unavailable && "text-muted-foreground")}
                  // With one terminal a click toggles it, so the list needs its own way in.
                  onContextMenu={event => {
                    event.preventDefault();
                    onListOpenChange(true);
                  }}
                />
              }
            />
          }
        >
          <SquareTerminal aria-hidden="true" className="size-4" />
          {count ? <span className="text-micro tabular-nums">{count}</span> : null}
          {unavailable ? <span className="text-micro">–</span> : null}
          {mark ? (
            <StateGlyph
              aria-hidden="true"
              size="sm"
              state={mark === "input" ? "attention" : "running"}
            />
          ) : null}
        </TooltipTrigger>
        <TooltipContent side="bottom" className="block max-w-72 whitespace-normal">
          <p className="font-medium">{[name, open, shortcut].filter(Boolean).join(" · ")}</p>
          {lines.map(line => (
            <p key={line} className="text-micro text-muted-foreground">
              {line}
            </p>
          ))}
        </TooltipContent>
      </Tooltip>
      <PopoverContent
        align="end"
        aria-label={m.session_work_terminal_list({}, { locale })}
        className="w-80 gap-1 p-1"
      >
        {children}
      </PopoverContent>
    </Popover>
  );
}
