import * as m from "@compozy/i18n/messages/terminal";
import { useLocale } from "@compozy/i18n/react";
import { Button, cn, StateGlyph, type StateGlyphState } from "@compozy/ui";
import { RotateCw } from "@compozy/ui/icons";

import { TERMINAL_ENTER_CLASS } from "../lib/terminal-motion";
import { terminalNotConfirmedNote } from "../lib/terminal-relaunch";
import type { TerminalInfo } from "../types";

export interface TerminalEndedBarProps {
  glyph: StateGlyphState;
  label: string;
  /** When it ended, and its exit code. */
  facts?: string;
  /** Why it did not start, or why it cannot. */
  note?: string;
  action?: { label: string; onClick: () => void };
  onClose?: () => void;
}

/** What happened to an ended terminal, and what the person can do next. */
export function TerminalEndedBar({
  glyph,
  label,
  facts,
  note,
  action,
  onClose,
}: TerminalEndedBarProps) {
  const locale = useLocale();
  return (
    <div
      className={cn(
        "flex min-h-11 flex-none flex-wrap items-center gap-x-2.5 gap-y-1 border-t border-line bg-canvas px-3 py-1.5 text-small-body text-subtle",
        TERMINAL_ENTER_CLASS
      )}
      data-testid="terminal-ended-bar"
      role="status"
    >
      <span className="flex shrink-0 items-center gap-2 font-medium text-fg">
        <StateGlyph size="sm" state={glyph} />
        {label}
      </span>
      {facts ? <span className="shrink-0 tabular-nums">{facts}</span> : null}
      {note ? <span className="min-w-0 text-fg-2">{note}</span> : null}
      {action || onClose ? (
        <span className="ms-auto flex items-center gap-1.5">
          {onClose ? (
            <Button onClick={onClose} size="sm" type="button" variant="ghost">
              {m.terminal_close_ended({}, { locale })}
            </Button>
          ) : null}
          {action ? (
            <Button
              aria-keyshortcuts="Enter"
              kbd="⏎"
              onClick={action.onClick}
              size="sm"
              type="button"
              variant="secondary"
            >
              <RotateCw aria-hidden="true" />
              {action.label}
            </Button>
          ) : null}
        </span>
      ) : null}
    </div>
  );
}

/** A command came back, and its port or its output did not confirm it. The process stays. */
export function TerminalNotConfirmedBar({ terminal }: { terminal: TerminalInfo }) {
  const locale = useLocale();
  const note = terminalNotConfirmedNote(terminal, locale);
  if (note === null) return null;
  return (
    <TerminalEndedBar
      glyph="attention"
      label={m.terminal_running_not_confirmed({}, { locale })}
      note={note}
    />
  );
}
