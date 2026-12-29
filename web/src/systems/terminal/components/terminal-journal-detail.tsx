import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/terminal";
import { useLocale } from "@compozy/i18n/react";
import { X } from "@compozy/ui/icons";

import {
  Button,
  DetailInspector,
  Eyebrow,
  MonoId,
  PropertyRow,
  formatAbsoluteTime,
} from "@compozy/ui";

import { terminalApprovalCopy, terminalExitCopy } from "../lib/terminal-copy";
import { formatTerminalJournalClock } from "../lib/terminal-journal-clock";
import { copyTerminalJournalCommand } from "../lib/terminal-journal-copy";
import { terminalRemoteAgentLabel, type TerminalRemoteOwner } from "../lib/terminal-owner";
import type { TerminalJournalEntry } from "../types";
import { TerminalJournalConfidence } from "./terminal-journal-confidence";
import { TerminalErrorHandoff } from "./terminal-error-handoff";
import { TerminalJournalOutput } from "./terminal-journal-output";

export interface TerminalJournalDetailProps {
  entry: TerminalJournalEntry;
  /** The zone of the reader, for the start time. */
  timeZone: string;
  /** Set when an agent on another computer opened the terminal of this command. */
  remoteOwner?: TerminalRemoteOwner;
  onClose: () => void;
  onOpenTerminal?: () => void;
  onCopyCommand?: (command: string) => void | Promise<void>;
  /** Close lives in the title only while the rail is inline. The drawer owns one. */
  inline?: boolean;
}

function focusOnMount(element: HTMLElement | null): void {
  element?.focus();
}

/**
 * The whole record for one command.
 *
 * Opening it puts the attribute columns away: they read better as rows here
 * than as columns fighting the command for width. Output size states the
 * byte count the row carries — not a reconstructed tail.
 */
export function TerminalJournalDetail({
  entry,
  timeZone,
  remoteOwner,
  onClose,
  onOpenTerminal,
  onCopyCommand,
  inline = false,
}: TerminalJournalDetailProps) {
  const locale = useLocale();
  const startedAt = formatAbsoluteTime(entry.started_at, locale);

  const outcome = terminalExitCopy(
    {
      cause: entry.exit_cause,
      code: entry.exit_code,
      signal: entry.signal,
    },
    locale
  );

  async function handleCopy(): Promise<void> {
    if (onCopyCommand) {
      await onCopyCommand(entry.command);
      return;
    }
    await copyTerminalJournalCommand(entry.command);
  }

  return (
    <DetailInspector
      aria-label={m.terminal_command_record({}, { locale })}
      className="h-full min-h-0"
      onOpenChange={open => {
        if (!open) onClose();
      }}
      open
      title={
        inline ? (
          <>
            <Eyebrow className="mr-auto">{m.terminal_command_record({}, { locale })}</Eyebrow>
            <Button
              aria-label={m.terminal_close_record({}, { locale })}
              onClick={onClose}
              size="icon-sm"
              type="button"
              variant="quiet"
            >
              <X aria-hidden="true" />
            </Button>
          </>
        ) : (
          m.terminal_command_record({}, { locale })
        )
      }
    >
      <div
        aria-label={m.terminal_command_record_details({}, { locale })}
        className="flex min-h-0 flex-1 flex-col overflow-y-auto wrap-anywhere focus-visible:shadow-focus-inset focus-visible:outline-none"
        data-testid="terminal-journal-detail"
        onKeyDown={event => {
          if (event.key !== "Escape" || !event.currentTarget.contains(event.target as Node)) return;
          event.stopPropagation();
          onClose();
        }}
        ref={focusOnMount}
        role="region"
        tabIndex={-1}
      >
        <div className="flex flex-col gap-2 px-4 py-3.5">
          <div className="rounded-xs bg-chat-fill-code px-2.5 py-2 font-mono text-form-input wrap-anywhere whitespace-pre-wrap text-fg">
            {entry.command}
          </div>
          {entry.terminal_id ? <MonoId size="sm" value={entry.terminal_id} /> : null}
        </div>

        <div className="flex flex-col gap-1 px-4 pb-3.5">
          <PropertyRow label={m.terminal_started({}, { locale })} mono valueTitle={startedAt}>
            {formatTerminalJournalClock(entry.started_at, { seconds: true, timeZone })}
          </PropertyRow>
          <PropertyRow label={m.terminal_ran_for({}, { locale })} mono>
            {entry.duration_ms === null
              ? m.terminal_unknown({}, { locale })
              : formatDuration(entry.duration_ms, locale)}
          </PropertyRow>
          <PropertyRow label={m.terminal_where({}, { locale })} mono>
            {entry.cwd}
          </PropertyRow>
          <PropertyRow
            label={m.terminal_result({}, { locale })}
          >{`${outcome.label} · ${outcome.code}`}</PropertyRow>
          <PropertyRow label={m.terminal_permission({}, { locale })}>
            {terminalApprovalCopy(entry.approval, locale)}
          </PropertyRow>
          <PropertyRow label={m.terminal_confidence({}, { locale })}>
            <TerminalJournalConfidence detectedBy={entry.detected_by} />
          </PropertyRow>
          <PropertyRow label={m.terminal_ran_under({}, { locale })}>
            {entry.profile_name}
          </PropertyRow>
          {remoteOwner ? (
            <PropertyRow
              data-testid="terminal-journal-opened-by"
              label={m.terminal_opened_by({}, { locale })}
            >
              {terminalRemoteAgentLabel(remoteOwner, locale)}
            </PropertyRow>
          ) : null}
        </div>

        <TerminalJournalOutput outputBytes={entry.output_bytes} truncated={entry.truncated} />

        <div className="flex flex-wrap gap-1.75 px-4 pb-4.5">
          <TerminalErrorHandoff
            code={entry.exit_code}
            profile={entry.profile_name}
            terminalId={entry.terminal_id}
            command={entry.command}
            commandId={entry.command_id}
          />
          <Button
            data-testid="terminal-journal-copy-command"
            onClick={() => {
              void handleCopy();
            }}
            size="sm"
            type="button"
            variant="secondary"
          >
            {m.terminal_copy_command({}, { locale })}
          </Button>
          {onOpenTerminal ? (
            <Button onClick={onOpenTerminal} size="sm" type="button" variant="secondary">
              {m.terminal_open_terminal({}, { locale })}
            </Button>
          ) : null}
        </div>
      </div>
    </DetailInspector>
  );
}

function formatDuration(durationMs: number, locale: Locale): string {
  if (durationMs < 1000) return `${durationMs}ms`;
  const seconds = durationMs / 1000;
  if (seconds < 60)
    return `${seconds.toLocaleString(locale, { minimumFractionDigits: 1, maximumFractionDigits: 1 })}s`;
  const minutes = Math.floor(seconds / 60);
  return `${minutes}m ${Math.round(seconds % 60)}s`;
}
