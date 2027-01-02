import * as m from "@compozy/i18n/messages/agent_editors";
import { useLocale } from "@compozy/i18n/react";
import { cn } from "@compozy/ui";
import { useQuery } from "@tanstack/react-query";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";

import type { AgentInstanceRef } from "../adapters/agent-instance-api";
import {
  toolCallLine,
  toolCallSummaryHasErrors,
  type CheckInToolSummary,
} from "../lib/agent-check-in-tool-calls";
import { agentInstanceOccurrenceCheckInOptions } from "../lib/query-options";
import type { AgentInstanceReadStatus, ReadEvidence, UnsatisfiedRead } from "../types";
import {
  CheckInToolCallRows,
  CheckInToolCallsDisclosure,
  IncompleteReadAlert,
  ReadEvidenceList,
} from "./check-in-tool-calls";

function OccurrenceRows({
  instance,
  occurrence,
  fallbackEvidence,
}: {
  instance: AgentInstanceRef;
  occurrence: string;
  fallbackEvidence?: readonly ReadEvidence[];
}) {
  const locale = useLocale();

  const computerId = useCurrentComputerId();
  const { data, isError, isPending } = useQuery(
    agentInstanceOccurrenceCheckInOptions(instance, occurrence, computerId)
  );
  if (isPending)
    return (
      <p className="text-small-body text-subtle">
        {m.agent_editors_loading_tool_calls({}, { locale })}
      </p>
    );
  const evidence =
    data && data.read_evidence && data.read_evidence.length > 0
      ? data.read_evidence
      : (fallbackEvidence ?? []);
  if (isError || !data || data.tool_calls.length === 0) {
    return (
      <div className="flex flex-col gap-2">
        {evidence.length > 0 ? <ReadEvidenceList evidence={evidence} /> : null}
        <p className="text-small-body text-subtle">
          {m.agent_editors_these_tool_calls_are_no_longer_kept({}, { locale })}
        </p>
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
  keptProposals,
  defaultOpen,
}: {
  instance: AgentInstanceRef | undefined;
  occurrence: string | undefined;
  summary: CheckInToolSummary | null | undefined;
  readStatus?: AgentInstanceReadStatus | null;
  readEvidence?: readonly ReadEvidence[];
  unsatisfiedReads?: readonly UnsatisfiedRead[];
  /** The report carries proposals, so the warning says that they stay. */
  keptProposals?: boolean;
  defaultOpen?: boolean;
}) {
  const locale = useLocale();

  const line = toolCallLine(summary, locale);
  const unsatisfied = unsatisfiedReads ?? [];
  const evidence = readEvidence ?? [];
  const hasIncomplete = readStatus === "incomplete_read" || unsatisfied.length > 0;

  if (!line && !hasIncomplete && evidence.length === 0) return null;

  return (
    <div className="flex flex-col gap-2">
      {hasIncomplete ? (
        <IncompleteReadAlert
          keptProposals={keptProposals}
          readStatus={readStatus}
          unsatisfied={unsatisfied}
        />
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
