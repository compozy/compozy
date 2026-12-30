import * as m from "@compozy/i18n/messages/session_background";
import { useLocale } from "@compozy/i18n/react";
/**
 * Live `Preview read` result card inside the Always-On Companion Panel (US-010).
 * Clearly distinct from a live check: displays a "Zero writes enforced" badge, live polling state,
 * `read_status`, `read_evidence`, `unsatisfied_reads`, `preview_summary`, `preview_proposals`, and
 * audited `tool_calls`.
 */
import { Eye, ShieldCheck, TriangleAlert, X } from "@compozy/ui/icons";

import { Alert, AlertDescription, AlertTitle, Button, Eyebrow, Pill, Spinner } from "@compozy/ui";

import {
  CheckInToolCallRows,
  CheckInToolCallsDisclosure,
  IncompleteReadAlert,
  JobReadStatusPill,
  ReadEvidenceList,
  summarizeToolCalls,
  type AgentInstanceOccurrence,
} from "@/systems/agent/companion-view";

import type { CompanionReadPreviewState } from "./always-on-companion-types";

export interface CompanionPreviewCardProps {
  preview: CompanionReadPreviewState;
  onDismiss: () => void;
}

function CompanionPreviewFinishedBody({ occurrence }: { occurrence: AgentInstanceOccurrence }) {
  const locale = useLocale();

  const quietWithoutContent =
    occurrence.result === "quiet" &&
    occurrence.preview_proposals.length === 0 &&
    !occurrence.preview_summary;

  return (
    <div className="flex flex-col gap-3">
      <p className="text-eyebrow text-subtle">
        {m.session_background_read_only_preview_no_writes_ran_and_no({}, { locale })}
      </p>

      <IncompleteReadAlert
        readStatus={occurrence.read_status}
        unsatisfied={occurrence.unsatisfied_reads}
      />

      {occurrence.preview_summary ? (
        <div className="flex flex-col gap-1 rounded-md border border-line-soft bg-card p-3">
          <Eyebrow className="text-subtle">
            {m.session_background_preview_briefing({}, { locale })}
          </Eyebrow>
          <h4 className="text-small-body font-medium text-fg-strong">
            {occurrence.preview_summary.title}
          </h4>
          <p className="text-small-body text-fg-2">{occurrence.preview_summary.body}</p>
        </div>
      ) : null}

      {occurrence.preview_proposals.length > 0 ? (
        <div className="flex flex-col gap-1.5">
          <Eyebrow className="text-subtle">
            {m.session_background_draft_proposals_not_sent({}, { locale })}
          </Eyebrow>
          <ul className="flex flex-col gap-1.5">
            {occurrence.preview_proposals.map(proposal => (
              <li
                className="flex flex-col gap-0.5 rounded-md border border-line-soft bg-card p-2.5"
                key={proposal.title}
              >
                <span className="text-small-body font-medium text-fg-strong">{proposal.title}</span>
                <span className="text-small-body text-muted-foreground">{proposal.body}</span>
              </li>
            ))}
          </ul>
        </div>
      ) : null}

      {quietWithoutContent ? (
        <p className="text-small-body text-muted-foreground">
          {m.session_background_quiet_preview_nothing_actionable_found({}, { locale })}
        </p>
      ) : null}

      {occurrence.read_evidence.length > 0 ? (
        <div className="flex flex-col gap-1.5">
          <Eyebrow className="text-subtle">
            {m.session_background_read_evidence({}, { locale })}
          </Eyebrow>
          <ReadEvidenceList evidence={occurrence.read_evidence} />
        </div>
      ) : null}

      {occurrence.tool_calls.length > 0 ? (
        <CheckInToolCallsDisclosure defaultOpen summary={summarizeToolCalls(occurrence.tool_calls)}>
          <CheckInToolCallRows calls={occurrence.tool_calls} />
        </CheckInToolCallsDisclosure>
      ) : null}
    </div>
  );
}

function CompanionPreviewPhaseBody({ preview }: { preview: CompanionReadPreviewState }) {
  const locale = useLocale();

  if (preview.phase === "running") {
    return (
      <div className="flex items-center gap-2 text-small-body text-muted-foreground">
        <Spinner aria-hidden="true" className="size-3.5" />
        <span>
          {m.session_background_running_read_only_preview_without_modifying_reports_or(
            {},
            { locale }
          )}
        </span>
      </div>
    );
  }
  if (preview.phase === "gated") {
    return (
      <Alert data-testid="companion-preview-gated-alert" variant="warning">
        <TriangleAlert aria-hidden="true" className="size-4" />
        <AlertTitle>{m.session_background_preview_could_not_run({}, { locale })}</AlertTitle>
        <AlertDescription>{preview.message}</AlertDescription>
      </Alert>
    );
  }
  if (preview.phase === "error") {
    return (
      <Alert variant="destructive">
        <TriangleAlert aria-hidden="true" className="size-4" />
        <AlertTitle>{m.session_background_preview_failed({}, { locale })}</AlertTitle>
        <AlertDescription>{preview.message}</AlertDescription>
      </Alert>
    );
  }
  if (preview.phase === "finished") {
    return <CompanionPreviewFinishedBody occurrence={preview.occurrence} />;
  }
  return null;
}

export function CompanionPreviewCard({ preview, onDismiss }: CompanionPreviewCardProps) {
  const locale = useLocale();

  if (preview.phase === "idle") return null;

  const title = preview.label
    ? m.session_background_preview_read_label({ label: preview.label }, { locale })
    : m.session_background_preview_read({}, { locale });

  return (
    <section
      aria-label={m.session_background_preview_read_result({}, { locale })}
      className="flex flex-col gap-3 bg-sunken p-4"
      data-testid="companion-read-preview"
    >
      <div className="flex items-start justify-between gap-2">
        <div className="flex min-w-0 flex-col gap-1">
          <div className="flex items-center gap-1.5">
            <Eye aria-hidden="true" className="size-3.5 shrink-0 text-brand-strong" />
            <h3 className="truncate text-small-body font-medium text-fg-strong">{title}</h3>
          </div>
          <div className="flex flex-wrap items-center gap-1.5">
            <Pill size="xs" tone="neutral">
              <ShieldCheck aria-hidden="true" className="size-3" />
              {m.session_background_zero_writes_enforced({}, { locale })}
            </Pill>
            {preview.phase === "finished" && preview.occurrence.read_status ? (
              <JobReadStatusPill status={preview.occurrence.read_status} />
            ) : null}
          </div>
        </div>
        <Button
          aria-label={m.session_background_dismiss_preview({}, { locale })}
          onClick={onDismiss}
          size="icon-xs"
          type="button"
          variant="quiet"
        >
          <X aria-hidden="true" />
        </Button>
      </div>

      <CompanionPreviewPhaseBody preview={preview} />
    </section>
  );
}
