"use client";

import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/terminal";
import { useLocale } from "@compozy/i18n/react";
import { Button } from "@compozy/ui";
import { useQuery } from "@tanstack/react-query";
import type { KeyboardEvent, ReactNode } from "react";

import type { ComputerId } from "@/lib/computer-scope";

import { useScrolledToEnd } from "../hooks/use-scrolled-to-end";
import { useWindowAutofocus } from "../hooks/use-terminal-autofocus";
import { useTerminalMoment } from "../hooks/use-terminal-moment";
import { isPlainEnter } from "../hooks/use-terminal-pane-surface";
import { useTerminalRunAgain } from "../hooks/use-terminal-run-again";
import { terminalSavedOutputQuery, terminalScope } from "../lib/query-options";
import { terminalDisplayTitle } from "../lib/terminal-copy";
import { terminalCommandLine, terminalEndedStatus } from "../lib/terminal-ended";
import { terminalEndedAt } from "../lib/terminal-moment";
import { terminalStartsAgainNow } from "../lib/terminal-relaunch";
import { terminalRun } from "../lib/terminal-run";
import type { TerminalEnded, TerminalInfo } from "../types";
import { TerminalEndedBar } from "./terminal-ended-bar";
import { TerminalSavedOutput } from "./terminal-saved-output";

export interface TerminalEndedPaneProps {
  terminal: TerminalInfo;
  ended: TerminalEnded;
  workspaceId: string;
  profile: string;
  computerId?: ComputerId;
  /** The window has the focus, so Enter runs the command again. */
  focused?: boolean;
  readOnly?: boolean;
  onClose?: () => void;
  onOpenSettings?: () => void;
  /** Opens the limit dialog, where a terminal can be closed. */
  onLimitReached?: () => void;
}

/** A terminal that a restart ended: its saved output, and the way to run it again. */
export function TerminalEndedPane({
  terminal,
  ended,
  workspaceId,
  profile,
  computerId,
  focused = false,
  readOnly = false,
  onClose,
  onOpenSettings,
  onLimitReached,
}: TerminalEndedPaneProps) {
  const locale = useLocale();
  const saved = ended.output === "saved";
  const output = useQuery({
    ...terminalSavedOutputQuery(
      terminalScope(workspaceId, profile, false, computerId),
      terminal.id,
      terminalRun(terminal),
      "ended"
    ),
    enabled: saved,
  });
  const screenRef = useWindowAutofocus<HTMLDivElement>(focused, { quiet: true });
  useScrolledToEnd(screenRef, output.data?.content);
  const { runAgain, refusal, isStarting } = useTerminalRunAgain({
    workspaceId,
    computerId,
    onRefused: next => {
      if (next.kind === "limit") onLimitReached?.();
    },
  });
  const starting = isStarting(terminal) || terminalStartsAgainNow(terminal);
  const status = terminalEndedStatus({ ended, relaunch: terminal.relaunch }, refusal, locale);
  const endedAt = useTerminalMoment(ended.at, terminalEndedAt);
  const actionLabel = readOnly ? undefined : status.actionLabel;

  function start() {
    // The button leaves the bar while the command starts, so the screen takes the keyboard.
    screenRef.current?.focus({ preventScroll: true, focusVisible: false });
    runAgain(terminal);
  }

  function startOnEnter(event: KeyboardEvent<HTMLElement>) {
    if (starting || !actionLabel || !isPlainEnter(event)) return;
    if (event.target !== event.currentTarget || window.getSelection()?.toString()) return;
    event.preventDefault();
    start();
  }

  return (
    <div
      className="flex min-h-0 min-w-0 flex-1 flex-col bg-terminal-bg"
      data-testid={`terminal-ended-${terminal.id}`}
    >
      <div
        aria-label={terminalDisplayTitle(terminal, locale)}
        aria-live="off"
        className="flex min-h-0 flex-1 flex-col overflow-auto px-3 py-3 focus-visible:shadow-focus-inset focus-visible:outline-none"
        onKeyDown={startOnEnter}
        ref={screenRef}
        role="log"
        tabIndex={0}
      >
        <TerminalEndedOutput
          commandLine={terminalCommandLine(terminal, ended)}
          ended={ended}
          error={output.error}
          onOpenSettings={onOpenSettings}
          onRetry={() => void output.refetch()}
          text={output.data?.content}
        />
      </div>
      {starting ? (
        <TerminalEndedBar glyph="running" label={m.terminal_starting_again({}, { locale })} />
      ) : (
        <TerminalEndedBar
          action={actionLabel ? { label: actionLabel, onClick: start } : undefined}
          facts={endedFacts(terminal, endedAt, status.facts, locale)}
          glyph={status.glyph}
          label={status.label}
          note={status.note}
          onClose={onClose}
        />
      )}
    </div>
  );
}

function endedFacts(
  terminal: TerminalInfo,
  endedAt: string,
  facts: ReturnType<typeof terminalEndedStatus>["facts"],
  locale: Locale
): string | undefined {
  if (facts === "none") return undefined;
  const code = terminal.exit?.code;
  if (facts === "code") {
    return code == null ? undefined : m.terminal_error_status({ code: String(code) }, { locale });
  }
  if (facts === "time" && code == null) return endedAt;
  const exit =
    code == null
      ? m.terminal_no_exit_code({}, { locale })
      : m.terminal_error_status({ code: String(code) }, { locale });
  return [endedAt, exit].filter(Boolean).join(" · ");
}

function TerminalEndedOutput({
  commandLine,
  ended,
  error,
  text,
  onOpenSettings,
  onRetry,
}: {
  commandLine: string | null;
  ended: TerminalEnded;
  error: Error | null;
  text: string | undefined;
  onOpenSettings?: () => void;
  onRetry: () => void;
}) {
  const locale = useLocale();
  if (ended.output === "off") {
    return (
      <TerminalNoOutput
        action={
          onOpenSettings ? (
            <Button
              className="mt-1.5"
              onClick={onOpenSettings}
              size="sm"
              type="button"
              variant="neutral"
            >
              {m.terminal_open_terminal_settings({}, { locale })}
            </Button>
          ) : undefined
        }
        commandLine={commandLine}
        description={m.terminal_output_saving_off({}, { locale })}
        title={m.terminal_output_not_saved({}, { locale })}
      />
    );
  }
  if (ended.output !== "saved") {
    return (
      <TerminalNoOutput
        commandLine={commandLine}
        description={
          ended.reason === "daemon_crashed"
            ? m.terminal_output_lost_in_crash({}, { locale })
            : m.terminal_output_lost_in_restart({}, { locale })
        }
        title={m.terminal_output_not_saved({}, { locale })}
      />
    );
  }
  if (error) {
    return (
      <TerminalNoOutput
        action={
          <Button className="mt-1.5" onClick={onRetry} size="sm" type="button" variant="neutral">
            {m.terminal_retry({}, { locale })}
          </Button>
        }
        commandLine={commandLine}
        description={error.message}
        title={m.terminal_couldnt_load_the_captured_output({}, { locale })}
      />
    );
  }
  return (
    <TerminalSavedOutput
      clipped={ended.clipped}
      commandLine={ended.clipped ? null : commandLine}
      text={text ?? ""}
    />
  );
}

/** The command alone, and why its output is not here. */
function TerminalNoOutput({
  commandLine,
  title,
  description,
  action,
}: {
  commandLine: string | null;
  title: string;
  description: string;
  action?: ReactNode;
}) {
  return (
    <div className="flex flex-col items-start gap-4">
      {commandLine ? <TerminalSavedOutput commandLine={commandLine} text="" /> : null}
      <div className="flex max-w-120 flex-col items-start gap-1 text-small-body">
        <p className="font-medium text-fg">{title}</p>
        <p className="text-pretty text-muted-foreground">{description}</p>
        {action}
      </div>
    </div>
  );
}
