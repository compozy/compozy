import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/terminal";
import { useLocale } from "@compozy/i18n/react";
import { Play } from "@compozy/ui/icons";

import {
  Button,
  hasKeyModifier,
  OwnerAvatar,
  Pill,
  TableCell,
  TableRow,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
  formatAbsoluteTime,
} from "@compozy/ui";

import { AgentMark } from "@/systems/agent/components/agent-mark";
import { useAgentIdentityView } from "@/systems/agent/hooks/use-agent-identity-view";

import { terminalApprovalCopy, terminalExitCopy } from "../lib/terminal-copy";
import { terminalJournalActorLabel } from "../lib/terminal-journal-actor";
import { formatTerminalJournalClock } from "../lib/terminal-journal-clock";
import { terminalRemoteAgentLabel, type TerminalRemoteOwner } from "../lib/terminal-owner";
import type { TerminalJournalEntry } from "../types";
import { TerminalJournalConfidence } from "./terminal-journal-confidence";

/** The terminal keeps the computer of the agent that opened it. A row has only the agent. */
function actorLabel(
  actor: TerminalJournalEntry["actor"],
  remoteOwner: TerminalRemoteOwner | undefined,
  locale: Locale
): string {
  const label = terminalJournalActorLabel(actor, locale);
  return actor.kind === "remote_agent" && remoteOwner?.agent_name?.trim() === actor.id.trim()
    ? terminalRemoteAgentLabel(remoteOwner, locale)
    : label;
}

export interface TerminalJournalRowProps {
  entry: TerminalJournalEntry;
  /** The zone of the reader, for the clock column. */
  timeZone: string;
  selected: boolean;
  /** The table is one composite: exactly one row is the Tab stop. */
  focusStop: boolean;
  /** Names the owning profile. Only the read-only all-profiles view sets it. */
  showOwner?: boolean;
  /** Set when an agent on another computer opened the terminal of this command. */
  remoteOwner?: TerminalRemoteOwner;
  /** Attribute columns fold away while the record rail is open. */
  compact?: boolean;
  onSelect: () => void;
  onReplay?: () => void;
}

/**
 * One command, read as a row.
 *
 * The command is the title; the folder and the terminal it ran in are demoted
 * beneath it. Everything else is an attribute. Rows are calm at rest — the one
 * warning on this screen marks a guess, never a failure.
 */
/** An id that is a machine id has no agent to name, so the kind label keeps standing in. */
function TerminalJournalActor({
  actor,
  remoteOwner,
}: {
  actor: TerminalJournalEntry["actor"];
  remoteOwner?: TerminalRemoteOwner;
}) {
  const locale = useLocale();

  const identity = useAgentIdentityView(actor.id);
  const label = actorLabel(actor, remoteOwner, locale);
  if (actor.kind !== "agent") {
    return (
      <>
        <OwnerAvatar
          name={label}
          ownerId={actor.id}
          // An agent on another computer is an agent, but no agent here has its face.
          ownerKind={actor.kind === "remote_agent" ? "agent" : actor.kind}
          size="sm"
        />
        <span className="min-w-0 flex-[1_1_4rem] truncate text-form-input text-fg" title={label}>
          {label}
        </span>
      </>
    );
  }
  return (
    <>
      <AgentMark
        appearance={identity.appearance}
        label={identity.known ? identity.label : label}
        quietIdle
        size={20}
        state="unknown"
      />
      <span className="min-w-0 flex-[1_1_4rem] truncate text-form-input text-fg">
        {identity.known ? identity.label : label}
      </span>
    </>
  );
}

export function TerminalJournalRow({
  entry,
  timeZone,
  selected,
  focusStop,
  showOwner = false,
  remoteOwner,
  compact = false,
  onSelect,
  onReplay,
}: TerminalJournalRowProps) {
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
  return (
    <TableRow
      aria-selected={selected}
      className="cursor-pointer focus-visible:shadow-focus-inset focus-visible:outline-none"
      data-selected={selected ? "" : undefined}
      data-state={selected ? "selected" : undefined}
      data-testid={`terminal-journal-row-${entry.command_id}`}
      onClick={onSelect}
      // The row opens the record, so it is operable the way a control is:
      // reachable by Tab, chosen by Enter or Space. A click-only row hides the
      // journal from anyone not using a mouse.
      onKeyDown={event => {
        if (event.target !== event.currentTarget || hasKeyModifier(event)) return;
        if (event.key === "ArrowDown" || event.key === "ArrowUp") {
          event.preventDefault();
          const sibling =
            event.key === "ArrowDown"
              ? event.currentTarget.nextElementSibling
              : event.currentTarget.previousElementSibling;
          if (sibling instanceof HTMLElement) sibling.focus();
          return;
        }
        if (event.key !== "Enter" && event.key !== " ") return;
        event.preventDefault();
        onSelect();
      }}
      role="row"
      tabIndex={focusStop ? 0 : -1}
    >
      <TableCell>
        <time
          className="font-mono tabular-nums whitespace-nowrap text-fg text-transcript-meta"
          dateTime={entry.started_at}
          title={startedAt}
        >
          {formatTerminalJournalClock(entry.started_at, { timeZone })}
        </time>
      </TableCell>
      <TableCell>
        <span className="flex min-w-0 flex-wrap items-center gap-1.5">
          {/* The actor's kind is the daemon's own: a system action is not a
              person, and folding it into `human` would put a face on the
              runtime. */}
          <TerminalJournalActor actor={entry.actor} remoteOwner={remoteOwner} />
          {showOwner ? (
            <Pill
              data-testid={`terminal-journal-owner-${entry.command_id}`}
              className="max-w-full truncate"
              mono
              size="xs"
              tone="neutral"
            >
              {entry.profile_name}
            </Pill>
          ) : null}
        </span>
      </TableCell>
      <TableCell className="min-w-0 whitespace-normal">
        <span className="block truncate font-mono text-code-block text-fg">{entry.command}</span>
        <span className="mt-0.75 block truncate font-mono text-eyebrow text-subtle">
          {entry.cwd}
          {entry.terminal_id ? ` · ${entry.terminal_id}` : null}
        </span>
      </TableCell>
      <TableCell>
        <Pill
          form={outcome.hollow ? "hollow" : "tint"}
          size="sm"
          tone={outcome.tone === "success" ? "success" : "neutral"}
        >
          {outcome.label}
        </Pill>
        <span className="mt-0.75 block font-mono text-eyebrow tabular-nums whitespace-nowrap text-subtle">
          {outcome.code}
        </span>
      </TableCell>
      {compact ? null : (
        <>
          <TableCell>
            <span className="text-form-input text-subtle">
              {terminalApprovalCopy(entry.approval, locale)}
            </span>
          </TableCell>
          <TableCell>
            <TerminalJournalConfidence
              detectedBy={entry.detected_by}
              testId={`terminal-journal-confidence-${entry.command_id}`}
            />
          </TableCell>
          <TableCell>
            {entry.recording && onReplay ? (
              <Tooltip>
                <TooltipTrigger
                  render={
                    <Button
                      aria-label={m.terminal_replay_command({ command: entry.command }, { locale })}
                      data-testid={`terminal-journal-replay-${entry.command_id}`}
                      onClick={event => {
                        event.stopPropagation();
                        onReplay();
                      }}
                      size="icon-sm"
                      type="button"
                      variant="quiet"
                    />
                  }
                >
                  <Play aria-hidden="true" />
                </TooltipTrigger>
                <TooltipContent side="left">
                  {m.terminal_replay_this_recording({}, { locale })}
                </TooltipContent>
              </Tooltip>
            ) : null}
          </TableCell>
        </>
      )}
    </TableRow>
  );
}
