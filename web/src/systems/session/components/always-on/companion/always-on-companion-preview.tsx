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
} from "@/systems/agent";

import type { CompanionReadPreviewState } from "./always-on-companion-types";

export interface CompanionPreviewCardProps {
  preview: CompanionReadPreviewState;
  onDismiss: () => void;
}

export function CompanionPreviewCard({ preview, onDismiss }: CompanionPreviewCardProps) {
  if (preview.phase === "idle") return null;

  const title = preview.label ? `Preview read · ${preview.label}` : "Preview read";

  return (
    <section
      aria-label="Preview read result"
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
              Zero writes enforced
            </Pill>
            {preview.phase === "finished" && preview.occurrence.read_status ? (
              <JobReadStatusPill status={preview.occurrence.read_status} />
            ) : null}
          </div>
        </div>
        <Button
          aria-label="Dismiss preview"
          onClick={onDismiss}
          size="icon-xs"
          type="button"
          variant="quiet"
        >
          <X aria-hidden="true" />
        </Button>
      </div>

      {preview.phase === "running" ? (
        <div className="flex items-center gap-2 text-small-body text-muted-foreground">
          <Spinner aria-hidden="true" className="size-3.5" />
          <span>Running read-only preview without modifying reports or schedules…</span>
        </div>
      ) : null}

      {preview.phase === "gated" ? (
        <Alert data-testid="companion-preview-gated-alert" variant="warning">
          <TriangleAlert aria-hidden="true" className="size-4" />
          <AlertTitle>Preview could not run</AlertTitle>
          <AlertDescription>{preview.message}</AlertDescription>
        </Alert>
      ) : null}

      {preview.phase === "error" ? (
        <Alert variant="destructive">
          <TriangleAlert aria-hidden="true" className="size-4" />
          <AlertTitle>Preview failed</AlertTitle>
          <AlertDescription>{preview.message}</AlertDescription>
        </Alert>
      ) : null}

      {preview.phase === "finished" ? (
        <div className="flex flex-col gap-3">
          <p className="text-eyebrow text-subtle">
            Read-only preview. No writes ran and no report or schedule state changed.
          </p>

          <IncompleteReadAlert
            readStatus={preview.occurrence.read_status}
            unsatisfied={preview.occurrence.unsatisfied_reads}
          />

          {preview.occurrence.preview_summary ? (
            <div className="flex flex-col gap-1 rounded-md border border-line-soft bg-card p-3">
              <Eyebrow className="text-subtle">Preview briefing</Eyebrow>
              <h4 className="text-small-body font-medium text-fg-strong">
                {preview.occurrence.preview_summary.title}
              </h4>
              <p className="text-small-body text-fg-2">{preview.occurrence.preview_summary.body}</p>
            </div>
          ) : null}

          {preview.occurrence.preview_proposals.length > 0 ? (
            <div className="flex flex-col gap-1.5">
              <Eyebrow className="text-subtle">Draft proposals (not sent)</Eyebrow>
              <ul className="flex flex-col gap-1.5">
                {preview.occurrence.preview_proposals.map(proposal => (
                  <li
                    className="flex flex-col gap-0.5 rounded-md border border-line-soft bg-card p-2.5"
                    key={proposal.title}
                  >
                    <span className="text-small-body font-medium text-fg-strong">
                      {proposal.title}
                    </span>
                    <span className="text-small-body text-muted-foreground">{proposal.body}</span>
                  </li>
                ))}
              </ul>
            </div>
          ) : null}

          {preview.occurrence.result === "quiet" &&
          preview.occurrence.preview_proposals.length === 0 &&
          !preview.occurrence.preview_summary ? (
            <p className="text-small-body text-muted-foreground">
              Quiet preview — nothing actionable found.
            </p>
          ) : null}

          {preview.occurrence.read_evidence.length > 0 ? (
            <div className="flex flex-col gap-1.5">
              <Eyebrow className="text-subtle">Read evidence</Eyebrow>
              <ReadEvidenceList evidence={preview.occurrence.read_evidence} />
            </div>
          ) : null}

          {preview.occurrence.tool_calls.length > 0 ? (
            <CheckInToolCallsDisclosure
              defaultOpen
              summary={summarizeToolCalls(preview.occurrence.tool_calls)}
            >
              <CheckInToolCallRows calls={preview.occurrence.tool_calls} />
            </CheckInToolCallsDisclosure>
          ) : null}
        </div>
      ) : null}
    </section>
  );
}
