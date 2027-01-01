import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent_editors";
import { useLocale } from "@compozy/i18n/react";
/** What a check-in's tools did: honest summary counts, read evidence, incomplete-read alerts, and per-call outcomes. */
import { Check, CheckCircle2, ShieldAlert, TriangleAlert, XCircle } from "@compozy/ui/icons";
import type { ReactNode } from "react";

import { Alert, AlertDescription, AlertTitle, Disclosure, Pill, cn } from "@compozy/ui";

import {
  isObservedFailure,
  readStatusMeta,
  summarizeToolCalls,
  toolCallLine,
  toolCallRows,
  toolCallSummaryHasErrors,
  unsatisfiedReadRows,
  type CheckInToolCall,
  type CheckInToolSummary,
} from "../lib/agent-check-in-tool-calls";
import type { AgentInstanceReadStatus, ReadEvidence, UnsatisfiedRead } from "../types";

/** Durable per-job or per-check read-verification pill (`Verified clean`, `Incomplete read`, `Tool error`, etc.). */
export function JobReadStatusPill({ status }: { status: string | null | undefined }) {
  const locale = useLocale();

  const meta = readStatusMeta(status, locale);
  if (!meta) return null;
  return (
    <Pill size="xs" tone={meta.tone}>
      {meta.label}
    </Pill>
  );
}

function incompleteReadCopy(
  unsatisfied: readonly UnsatisfiedRead[],
  keptProposals: boolean,
  locale: Locale
) {
  if (!isObservedFailure(unsatisfied)) {
    return {
      title: m.agent_editors_could_not_verify_required_reads({}, { locale }),
      body: m.agent_editors_no_absence_claim_was_made_because_required_external_reads_were_incomplete(
        {},
        { locale }
      ),
    };
  }
  return {
    title: m.agent_editors_this_check_is_incomplete({}, { locale }),
    body: keptProposals
      ? m.agent_editors_incomplete_check_kept_proposals({}, { locale })
      : m.agent_editors_incomplete_check_cannot_say_nothing_new({}, { locale }),
  };
}

/**
 * The one warning for a check that could not read a source: a declared read failed, a read that the
 * agent chose failed, or a check kept its proposals although a source did not answer.
 */
export function IncompleteReadAlert({
  unsatisfied,
  readStatus,
  keptProposals = false,
  className,
}: {
  unsatisfied: readonly UnsatisfiedRead[];
  readStatus?: AgentInstanceReadStatus | string | null;
  keptProposals?: boolean;
  className?: string;
}) {
  const locale = useLocale();

  if (unsatisfied.length === 0 && readStatus !== "incomplete_read") return null;
  const copy = incompleteReadCopy(unsatisfied, keptProposals, locale);
  const rows = unsatisfiedReadRows(unsatisfied, locale);
  return (
    <Alert className={className} data-testid="incomplete-read-alert" variant="warning">
      <TriangleAlert aria-hidden="true" className="size-4" />
      <AlertTitle>{copy.title}</AlertTitle>
      <AlertDescription className="flex flex-col gap-1.5">
        <p>{copy.body}</p>
        {rows.length > 0 ? (
          <ul className="flex list-disc flex-col gap-1 ps-4 text-small-body wrap-anywhere">
            {rows.map(row => (
              <li key={row.key}>
                <span className="font-medium text-fg">{row.name}</span>
                {row.server ? <span className="text-subtle"> {row.server}</span> : null}
                <span> — {row.reason} </span>
                {row.code ? (
                  <span className="font-mono text-mono-id text-subtle">({row.code})</span>
                ) : null}
              </li>
            ))}
          </ul>
        ) : null}
      </AlertDescription>
    </Alert>
  );
}

/** Bounded read evidence returned by a verified check, scheduled briefing, or `Preview read`. */
export function ReadEvidenceList({
  evidence,
  className,
}: {
  evidence: readonly ReadEvidence[];
  className?: string;
}) {
  const locale = useLocale();

  if (evidence.length === 0) return null;
  return (
    <ul
      aria-label={m.agent_editors_read_evidence({}, { locale })}
      className={cn("flex flex-col gap-2", className)}
    >
      {evidence.map(item => (
        <li
          className="flex flex-col gap-1 rounded-md border border-line-soft bg-sunken px-3 py-2"
          key={`${item.read_id}-${item.call_seq}`}
        >
          <div className="flex flex-wrap items-center gap-2">
            <span className="min-w-0 flex-1 truncate text-small-body font-medium text-fg">
              {item.resource_ref || item.read_id}
            </span>
            <Pill size="xs" tone={item.complete ? "success" : "warning"}>
              {item.complete ? (
                <>
                  <CheckCircle2 aria-hidden="true" className="size-3" />
                  {m.agent_editors_complete_read({}, { locale })}
                </>
              ) : (
                m.agent_editors_partial_read({}, { locale })
              )}
            </Pill>
          </div>
          {item.summary ? <p className="text-small-body text-fg-2">{item.summary}</p> : null}
          {item.baseline_ref ? (
            <span className="text-eyebrow text-subtle">
              {m.agent_editors_baseline({}, { locale })}
              {item.baseline_ref}
            </span>
          ) : null}
        </li>
      ))}
    </ul>
  );
}

/** Each call: tool and server, read or change, permission decision, execution outcome, and duration. */
export function CheckInToolCallRows({ calls }: { calls: readonly CheckInToolCall[] }) {
  const locale = useLocale();

  return (
    <ul
      aria-label={m.agent_editors_tool_calls({}, { locale })}
      className="flex flex-col divide-y divide-line-soft"
    >
      {toolCallRows(calls, locale).map(row => (
        <li className="flex flex-col gap-1 py-1.5" key={row.key}>
          <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
            <span className="flex min-w-0 flex-1 items-baseline gap-1.5">
              <span className="truncate text-small-body font-medium text-fg">{row.title}</span>
              {row.server ? (
                <span className="truncate text-meta text-subtle">{row.server}</span>
              ) : null}
            </span>
            <Pill size="xs" tone="neutral">
              {row.access === "Read"
                ? m.agent_editors_read({}, { locale })
                : m.agent_editors_change({}, { locale })}
            </Pill>
            <Pill size="xs" tone={row.allowed ? "neutral" : "destructive"}>
              {row.decision}
            </Pill>
            {row.allowed ? (
              <Pill size="xs" tone={row.failed ? "destructive" : "success"}>
                {row.failed ? (
                  <>
                    <XCircle aria-hidden="true" className="size-3" />
                    {m.agent_editors_failed({}, { locale })}
                  </>
                ) : (
                  <>
                    <Check aria-hidden="true" className="size-3" />
                    OK
                  </>
                )}
              </Pill>
            ) : (
              <Pill size="xs" tone="warning">
                <ShieldAlert aria-hidden="true" className="size-3" />
                {m.agent_editors_blocked({}, { locale })}
              </Pill>
            )}
            {row.effect ? (
              <Pill size="xs" tone="warning">
                {row.effect}
              </Pill>
            ) : null}
            {row.duration ? (
              <span className="text-meta text-subtle tabular-nums">{row.duration}</span>
            ) : null}
          </div>
          {row.failed && row.errorCode ? (
            <p className="text-eyebrow text-destructive">
              {m.agent_editors_error({}, { locale })}
              <span className="font-mono text-mono-id">{row.errorCode}</span>
            </p>
          ) : null}
          {row.matchedReadIds.length > 0 ? (
            <p className="text-eyebrow text-subtle">
              {m.agent_editors_verified_required_read({}, { locale })}{" "}
              <span className="text-fg-2">{row.matchedReadIds.join(", ")}</span>
            </p>
          ) : null}
        </li>
      ))}
    </ul>
  );
}

/** The count line as a disclosure; nothing at all when the check-in used no tools. */
export function CheckInToolCallsDisclosure({
  summary,
  defaultOpen = false,
  className,
  children,
}: {
  summary: CheckInToolSummary | null | undefined;
  defaultOpen?: boolean;
  className?: string;
  children: ReactNode;
}) {
  const locale = useLocale();

  const line = toolCallLine(summary, locale);
  if (!line) return null;
  const hasErrors = toolCallSummaryHasErrors(summary);
  return (
    <Disclosure
      className={cn(hasErrors && "[&>button]:text-warning", className)}
      defaultOpen={defaultOpen}
      label={line}
    >
      <div className="pt-1">{children}</div>
    </Disclosure>
  );
}

/** A check-in history row's calls, already read with the row. */
export function CheckInHistoryToolCalls({
  calls,
  evidence,
  readStatus,
  unsatisfiedReads,
  keptProposals,
}: {
  calls: readonly CheckInToolCall[];
  evidence?: readonly ReadEvidence[];
  readStatus?: AgentInstanceReadStatus | null;
  unsatisfiedReads?: readonly UnsatisfiedRead[];
  /** The check told you something although a source did not answer. */
  keptProposals?: boolean;
}) {
  const unsatisfied = unsatisfiedReads ?? [];
  const hasIncomplete = readStatus === "incomplete_read" || unsatisfied.length > 0;
  return (
    <div className="flex w-full flex-col gap-2">
      {hasIncomplete ? (
        <IncompleteReadAlert
          keptProposals={keptProposals}
          readStatus={readStatus}
          unsatisfied={unsatisfied}
        />
      ) : null}
      <CheckInToolCallsDisclosure
        className="w-full"
        defaultOpen={hasIncomplete}
        summary={summarizeToolCalls(calls)}
      >
        <div className="flex flex-col gap-2.5">
          {evidence && evidence.length > 0 ? <ReadEvidenceList evidence={evidence} /> : null}
          <CheckInToolCallRows calls={calls} />
        </div>
      </CheckInToolCallsDisclosure>
    </div>
  );
}
