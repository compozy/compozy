/** What a check-in's tools did: honest summary counts, read evidence, incomplete-read alerts, and per-call outcomes. */
import { Check, CheckCircle2, ShieldAlert, TriangleAlert, XCircle } from "@compozy/ui/icons";
import { useQuery } from "@tanstack/react-query";
import type { ReactNode } from "react";

import { Alert, AlertDescription, AlertTitle, Disclosure, Pill, cn } from "@compozy/ui";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";

import type { AgentInstanceRef } from "../adapters/agent-instance-api";
import {
  readStatusMeta,
  summarizeToolCalls,
  toolCallLine,
  toolCallRows,
  toolCallSummaryHasErrors,
  unsatisfiedReadReasonLabel,
  type CheckInToolCall,
  type CheckInToolSummary,
} from "../lib/agent-check-in-tool-calls";
import { agentInstanceOccurrenceCheckInOptions } from "../lib/query-options";
import type { AgentInstanceReadStatus, ReadEvidence, UnsatisfiedRead } from "../types";

/** Durable per-job or per-check read-verification pill (`Verified clean`, `Incomplete read`, `Tool error`, etc.). */
export function JobReadStatusPill({ status }: { status: string | null | undefined }) {
  const meta = readStatusMeta(status);
  if (!meta) return null;
  return (
    <Pill size="xs" tone={meta.tone}>
      {meta.label}
    </Pill>
  );
}

/** Single canonical `@compozy/ui` warning alert whenever `required_reads` could not be verified. */
export function IncompleteReadAlert({
  unsatisfied,
  readStatus,
  className,
}: {
  unsatisfied: readonly UnsatisfiedRead[];
  readStatus?: AgentInstanceReadStatus | string | null;
  className?: string;
}) {
  if (unsatisfied.length === 0 && readStatus !== "incomplete_read") return null;
  return (
    <Alert className={className} data-testid="incomplete-read-alert" variant="warning">
      <TriangleAlert aria-hidden="true" className="size-4" />
      <AlertTitle>Could not verify required reads</AlertTitle>
      <AlertDescription className="flex flex-col gap-1.5">
        <p>No absence claim was made because required external reads were incomplete.</p>
        {unsatisfied.length > 0 ? (
          <ul className="flex list-disc flex-col gap-1 ps-4 text-small-body">
            {unsatisfied.map(item => (
              <li key={`${item.read_id}:${item.reason}`}>
                <span className="font-medium text-fg">{item.read_id}</span>
                <span> — {unsatisfiedReadReasonLabel(item.reason)} </span>
                <span className="font-mono text-mono-id text-subtle">({item.reason})</span>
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
  if (evidence.length === 0) return null;
  return (
    <ul aria-label="Read evidence" className={cn("flex flex-col gap-2", className)}>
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
                  Complete read
                </>
              ) : (
                "Partial read"
              )}
            </Pill>
          </div>
          {item.summary ? <p className="text-small-body text-fg-2">{item.summary}</p> : null}
          {item.baseline_ref ? (
            <span className="text-eyebrow text-subtle">Baseline: {item.baseline_ref}</span>
          ) : null}
        </li>
      ))}
    </ul>
  );
}

/** Each call: tool and server, read or change, permission decision, execution outcome, and duration. */
export function CheckInToolCallRows({ calls }: { calls: readonly CheckInToolCall[] }) {
  return (
    <ul aria-label="Tool calls" className="flex flex-col divide-y divide-line-soft">
      {toolCallRows(calls).map(row => (
        <li className="flex flex-col gap-1 py-1.5" key={row.key}>
          <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
            <span className="flex min-w-0 flex-1 items-baseline gap-1.5">
              <span className="truncate text-small-body font-medium text-fg">{row.title}</span>
              {row.server ? (
                <span className="truncate text-meta text-subtle">{row.server}</span>
              ) : null}
            </span>
            <Pill size="xs" tone="neutral">
              {row.access}
            </Pill>
            <Pill size="xs" tone={row.allowed ? "neutral" : "destructive"}>
              {row.decision}
            </Pill>
            {row.allowed ? (
              <Pill size="xs" tone={row.failed ? "destructive" : "success"}>
                {row.failed ? (
                  <>
                    <XCircle aria-hidden="true" className="size-3" />
                    Failed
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
                Blocked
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
              Error: <span className="font-mono text-mono-id">{row.errorCode}</span>
            </p>
          ) : null}
          {row.matchedReadIds.length > 0 ? (
            <p className="text-eyebrow text-subtle">
              Verified required read:{" "}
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
  const line = toolCallLine(summary);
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

function OccurrenceRows({
  instance,
  occurrence,
  fallbackEvidence,
}: {
  instance: AgentInstanceRef;
  occurrence: string;
  fallbackEvidence?: readonly ReadEvidence[];
}) {
  const computerId = useCurrentComputerId();
  const { data, isError, isPending } = useQuery(
    agentInstanceOccurrenceCheckInOptions(instance, occurrence, computerId)
  );
  if (isPending) return <p className="text-small-body text-subtle">Loading tool calls…</p>;
  const evidence =
    data && data.read_evidence && data.read_evidence.length > 0
      ? data.read_evidence
      : (fallbackEvidence ?? []);
  if (isError || !data || data.tool_calls.length === 0) {
    return (
      <div className="flex flex-col gap-2">
        {evidence.length > 0 ? <ReadEvidenceList evidence={evidence} /> : null}
        <p className="text-small-body text-subtle">These tool calls are no longer kept.</p>
      </div>
    );
  }
  return (
    <div className="flex flex-col gap-2.5">
      {evidence.length > 0 ? <ReadEvidenceList evidence={evidence} /> : null}
      <CheckInToolCallRows calls={data.tool_calls} />
    </div>
  );
}

function ReportToolCallsDetail({
  instance,
  occurrence,
  summary,
  line,
  evidence,
  defaultOpen,
}: {
  instance: AgentInstanceRef | undefined;
  occurrence: string | undefined;
  summary: CheckInToolSummary | null | undefined;
  line: string | null;
  evidence: readonly ReadEvidence[];
  defaultOpen: boolean;
}) {
  if (!line) {
    return evidence.length > 0 ? <ReadEvidenceList evidence={evidence} /> : null;
  }
  if (!instance || !occurrence) {
    return (
      <div className="flex flex-col gap-2">
        <p
          className={cn(
            "text-meta",
            toolCallSummaryHasErrors(summary) ? "text-warning" : "text-muted-foreground"
          )}
        >
          {line}
        </p>
        {evidence.length > 0 ? <ReadEvidenceList evidence={evidence} /> : null}
      </div>
    );
  }
  return (
    <CheckInToolCallsDisclosure defaultOpen={defaultOpen} summary={summary}>
      <OccurrenceRows fallbackEvidence={evidence} instance={instance} occurrence={occurrence} />
    </CheckInToolCallsDisclosure>
  );
}

/**
 * A report's honest tool-call audit. Surfaces `incomplete_read` alerts unconditionally, shows
 * error counts prominently, and loads per-call rows + read evidence when opened.
 */
export function ReportToolCalls({
  instance,
  occurrence,
  summary,
  readStatus,
  readEvidence,
  unsatisfiedReads,
  defaultOpen,
}: {
  instance: AgentInstanceRef | undefined;
  occurrence: string | undefined;
  summary: CheckInToolSummary | null | undefined;
  readStatus?: AgentInstanceReadStatus | null;
  readEvidence?: readonly ReadEvidence[];
  unsatisfiedReads?: readonly UnsatisfiedRead[];
  defaultOpen?: boolean;
}) {
  const line = toolCallLine(summary);
  const unsatisfied = unsatisfiedReads ?? [];
  const evidence = readEvidence ?? [];
  const hasIncomplete = readStatus === "incomplete_read" || unsatisfied.length > 0;

  if (!line && !hasIncomplete && evidence.length === 0) return null;

  return (
    <div className="flex flex-col gap-2">
      {hasIncomplete ? (
        <IncompleteReadAlert readStatus={readStatus} unsatisfied={unsatisfied} />
      ) : null}
      <ReportToolCallsDetail
        defaultOpen={defaultOpen ?? hasIncomplete}
        evidence={evidence}
        instance={instance}
        line={line}
        occurrence={occurrence}
        summary={summary}
      />
    </div>
  );
}

/** A check-in history row's calls, already read with the row. */
export function CheckInHistoryToolCalls({
  calls,
  evidence,
  readStatus,
  unsatisfiedReads,
}: {
  calls: readonly CheckInToolCall[];
  evidence?: readonly ReadEvidence[];
  readStatus?: AgentInstanceReadStatus | null;
  unsatisfiedReads?: readonly UnsatisfiedRead[];
}) {
  const unsatisfied = unsatisfiedReads ?? [];
  const hasIncomplete = readStatus === "incomplete_read" || unsatisfied.length > 0;
  return (
    <div className="flex w-full flex-col gap-2">
      {hasIncomplete ? (
        <IncompleteReadAlert readStatus={readStatus} unsatisfied={unsatisfied} />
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
