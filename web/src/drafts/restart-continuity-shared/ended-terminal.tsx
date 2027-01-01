/** A terminal window after a restart: the saved screen, and one bar that says what happened. */
import { RotateCw } from "@compozy/ui/icons";
import type { ReactNode } from "react";

import {
  Button,
  cn,
  Pill,
  StateGlyph,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
  type StateGlyphState,
} from "@compozy/ui";

import { TERMINAL_ENTER_CLASS } from "@/systems/terminal/lib/terminal-motion";

export interface TerminalLine {
  text: string;
  tone?: "muted" | "ok" | "bad" | "prompt";
}

const LINE_TONE: Record<NonNullable<TerminalLine["tone"]>, string> = {
  muted: "text-terminal-ansi-8",
  ok: "text-terminal-ansi-2",
  bad: "text-terminal-ansi-1",
  prompt: "text-terminal-ansi-15",
};

export interface EndedTerminalBar {
  glyph: StateGlyphState;
  label: string;
  /** When it ended, and its exit code when one exists. */
  facts?: string;
  /** Why it did not start again, or why it cannot. */
  note?: string;
  action?: { label: string; onClick: () => void };
  onClose?: () => void;
}

export interface EndedTerminalPaneProps {
  /** A quiet line over the output: the start of a long log is gone. */
  clipped?: boolean;
  /** The saved screen. */
  lines: readonly TerminalLine[];
  /** Says why no screen exists. */
  empty?: { title: string; description: string; action?: ReactNode };
  /** Separates the saved screen from the output of the new run. */
  divider?: string;
  /** Output of the new run, after the divider. */
  fresh?: readonly TerminalLine[];
  cursor?: boolean;
  bar?: EndedTerminalBar;
}

export function EndedTerminalPane({
  clipped = false,
  lines,
  empty,
  divider,
  fresh = [],
  cursor = false,
  bar,
}: EndedTerminalPaneProps) {
  return (
    <div className="flex min-h-0 min-w-0 flex-1 flex-col bg-terminal-bg">
      {empty ? (
        <div className="flex min-h-0 flex-1 flex-col items-start gap-4 overflow-y-auto px-4 py-3">
          <Screen lines={lines} />
          <div className="flex max-w-120 flex-col items-start gap-1 text-small-body">
            <p className="font-medium text-fg">{empty.title}</p>
            <p className="text-pretty text-muted-foreground">{empty.description}</p>
            {empty.action}
          </div>
        </div>
      ) : (
        <div className="flex min-h-0 flex-1 flex-col overflow-auto px-4 py-3">
          {clipped ? (
            <p className="pb-2 text-meta text-muted-foreground">
              The start of this output is gone. Only the end was kept.
            </p>
          ) : null}
          <Screen dim={Boolean(divider)} lines={lines} />
          {divider ? (
            <div className="flex items-center gap-3 py-3 text-meta text-muted-foreground">
              <span>{divider}</span>
              <span aria-hidden="true" className="h-px flex-1 bg-line" />
            </div>
          ) : null}
          <Screen cursor={cursor} lines={fresh} />
        </div>
      )}
      {bar ? <EndedBar {...bar} /> : null}
    </div>
  );
}

function Screen({
  lines,
  dim = false,
  cursor = false,
}: {
  lines: readonly TerminalLine[];
  dim?: boolean;
  cursor?: boolean;
}) {
  if (lines.length === 0 && !cursor) return null;
  return (
    <pre
      className={cn(
        "font-mono text-terminal wrap-anywhere whitespace-pre-wrap text-terminal-ansi-7",
        dim && "opacity-60"
      )}
    >
      {lines.map((line, index) => (
        <span className={cn("block min-h-lh", line.tone && LINE_TONE[line.tone])} key={index}>
          {line.text}
        </span>
      ))}
      {cursor ? <span aria-hidden="true" className="inline-block h-lh w-2 bg-terminal-fg" /> : null}
    </pre>
  );
}

function EndedBar({ glyph, label, facts, note, action, onClose }: EndedTerminalBar) {
  return (
    <div
      className={cn(
        "flex min-h-11 flex-none flex-wrap items-center gap-x-2.5 gap-y-1 border-t border-line bg-canvas px-3 py-1.5 text-small-body text-subtle",
        TERMINAL_ENTER_CLASS
      )}
      role="status"
    >
      <span className="flex shrink-0 items-center gap-2 font-medium text-fg">
        <StateGlyph size="sm" state={glyph} />
        {label}
      </span>
      {facts ? <span className="shrink-0 tabular-nums">{facts}</span> : null}
      {note ? <span className="min-w-0 text-fg-2">{note}</span> : null}
      <span className="ms-auto flex items-center gap-1.5">
        {onClose ? (
          <Button onClick={onClose} size="sm" type="button" variant="ghost">
            Close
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
    </div>
  );
}

/** The head says that CompozyOS starts this command again after a restart. */
export function StartsAgainMark() {
  return (
    <Tooltip>
      <TooltipTrigger render={<span className="inline-flex shrink-0 max-sm:hidden" />}>
        <Pill form="plain" size="sm" tone="neutral">
          <RotateCw aria-hidden="true" className="size-3" />
          <span className="@max-lg/topbar:sr-only">Starts again after a restart</span>
        </Pill>
      </TooltipTrigger>
      <TooltipContent>
        The agent marked this command as safe to repeat. Turn it off in the session’s terminal list.
      </TooltipContent>
    </Tooltip>
  );
}
