import * as m from "@compozy/i18n/messages/terminal";
import { useLocale } from "@compozy/i18n/react";
import { cn } from "@compozy/ui";
import { useQuery } from "@tanstack/react-query";
import { useRef } from "react";

import { useScrolledToEnd } from "../hooks/use-scrolled-to-end";
import { useTerminalMoment } from "../hooks/use-terminal-moment";
import { terminalSavedOutputQuery, type TerminalProfileQueryScope } from "../lib/query-options";
import { terminalCameBackAt, terminalStartedAgainAt } from "../lib/terminal-moment";
import { terminalRun } from "../lib/terminal-run";
import type { TerminalInfo } from "../types";

export interface TerminalSavedOutputProps {
  commandLine?: string | null;
  text: string;
  /** The daemon kept only the end of a long output. */
  clipped?: boolean;
  dim?: boolean;
}

/** Saved output as text. It has no cursor, because no process is behind it. */
export function TerminalSavedOutput({
  commandLine,
  text,
  clipped = false,
  dim = false,
}: TerminalSavedOutputProps) {
  const locale = useLocale();
  const output = text.replace(/\r\n/g, "\n").replace(/\n+$/, "");
  return (
    <>
      {clipped ? (
        // The screen opens at its end, so the notice stays over the lines that scroll under it.
        <p className="sticky -top-3 z-10 -mt-3 bg-terminal-bg pt-3 pb-2 text-meta text-muted-foreground">
          {m.terminal_output_clipped({}, { locale })}
        </p>
      ) : null}
      <pre
        className={cn(
          "font-mono text-terminal wrap-anywhere whitespace-pre-wrap text-terminal-ansi-7",
          dim && "opacity-60"
        )}
      >
        {commandLine ? <span className="block text-terminal-ansi-15">{commandLine}</span> : null}
        {output}
      </pre>
    </>
  );
}

/**
 * The output from before the restart, over the run that replaced it. It stays
 * until that run ends, because the daemon keeps it for the same time.
 */
export function TerminalEarlierOutput({
  scope,
  terminal,
}: {
  scope: TerminalProfileQueryScope;
  terminal: TerminalInfo;
}) {
  const locale = useLocale();
  const run = terminalRun(terminal);
  const shown = run > 1 && terminal.state === "running";
  const { data } = useQuery({
    ...terminalSavedOutputQuery(scope, terminal.id, run - 1, "previous"),
    enabled: shown,
  });
  const startedAgain = useTerminalMoment(
    terminal.created_at,
    terminal.relaunch ? terminalCameBackAt : terminalStartedAgainAt
  );
  const scrollerRef = useRef<HTMLDivElement | null>(null);
  useScrolledToEnd(scrollerRef, data?.content);
  // A run without saved output has nothing to separate.
  if (!shown || !data || data.content.trim() === "") return null;
  return (
    <div
      className="flex max-h-2/5 min-h-0 flex-none flex-col bg-terminal-bg"
      data-testid="terminal-earlier-output"
    >
      <div
        aria-label={m.terminal_earlier_output({}, { locale })}
        className="min-h-0 overflow-auto px-3 pt-3 focus-visible:shadow-focus-inset focus-visible:outline-none"
        ref={scrollerRef}
        role="log"
        aria-live="off"
        tabIndex={0}
      >
        <TerminalSavedOutput clipped={data.truncated} dim text={data.content} />
      </div>
      <div className="flex flex-none items-center gap-3 px-3 py-3 text-meta text-muted-foreground">
        <span>{startedAgain}</span>
        <span aria-hidden="true" className="h-px flex-1 bg-line" />
      </div>
    </div>
  );
}
