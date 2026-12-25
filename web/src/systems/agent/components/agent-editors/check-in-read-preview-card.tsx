import { type Locale, getLocale } from "@compozy/i18n";
import { checkInDurationLabel } from "../../lib/agent-check-in-tool-calls";
import * as m from "@compozy/i18n/messages/agent_editors";
import { useLocale } from "@compozy/i18n/react";
/**
 * Test & Verify card (`S5`): isolated zero-write `Preview read`, dry-run `Check gates`,
 * and live `Run check`, rendering bounded `read_evidence`, `unsatisfied_reads`,
 * `preview_summary`, `preview_proposals`, and audited `tool_calls`.
 */
import {
  Check,
  CheckCircle2,
  CircleAlert,
  Eye,
  Play,
  ShieldAlert,
  ShieldCheck,
  SlidersHorizontal,
  TriangleAlert,
  X,
  XCircle,
} from "@compozy/ui/icons";

import {
  Alert,
  AlertDescription,
  AlertTitle,
  Button,
  Eyebrow,
  FieldHeader,
  HelpTip,
  Pill,
  Spinner,
  type PillTone,
} from "@compozy/ui";

import type { ReadPreviewModel } from "../../hooks/use-agent-instance-checks";
import type { AgentInstanceOccurrence, ReadEvidence, UnsatisfiedRead } from "../../types";
import { EditorCard } from "./rich-controls";

type OccurrenceToolCall = AgentInstanceOccurrence["tool_calls"][number];

function previewStatusPill(
  occurrence: AgentInstanceOccurrence,
  locale: Locale = getLocale()
): { label: string; tone: PillTone } {
  const unsatisfied = occurrence.unsatisfied_reads ?? [];
  if (occurrence.read_status === "incomplete_read" || unsatisfied.length > 0) {
    return { label: m.agent_editors_incomplete_read({}, { locale }), tone: "warning" };
  }
  if (occurrence.read_status === "failed" || occurrence.result === "failed") {
    return { label: m.agent_editors_failed({}, { locale }), tone: "destructive" };
  }
  if (occurrence.read_status === "skipped" || occurrence.result === "skipped") {
    return { label: m.agent_editors_skipped({}, { locale }), tone: "neutral" };
  }
  return { label: m.agent_editors_verified_clean({}, { locale }), tone: "success" };
}

function toolLabel(toolId: string): string {
  return (toolId.split("__").at(-1) ?? toolId).replace(/_/g, " ");
}

function PreviewEvidenceList({ evidence }: { evidence: readonly ReadEvidence[] }) {
  const locale = useLocale();

  if (evidence.length === 0) return null;
  return (
    <div className="flex flex-col gap-2">
      <Eyebrow className="text-subtle">{m.agent_editors_read_evidence({}, { locale })}</Eyebrow>
      <ul
        aria-label={m.agent_editors_read_evidence({}, { locale })}
        className="flex flex-col gap-2"
      >
        {evidence.map(item => (
          <li
            className="flex flex-col gap-1 rounded-md border border-line-soft bg-canvas px-3 py-2.5"
            key={`${item.read_id}-${item.call_seq}`}
          >
            <div className="flex flex-wrap items-center justify-between gap-2">
              <span className="min-w-0 flex-1 truncate text-small-body font-medium text-fg">
                {item.resource_ref || item.tool_id}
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
            <p className="text-small-body text-fg-2">{item.summary}</p>
            {item.baseline_ref ? (
              <span className="text-eyebrow text-subtle">
                {m.agent_editors_baseline({}, { locale })}
                {item.baseline_ref}
              </span>
            ) : null}
          </li>
        ))}
      </ul>
    </div>
  );
}

function PreviewUnsatisfiedAlert({ unsatisfied }: { unsatisfied: readonly UnsatisfiedRead[] }) {
  const locale = useLocale();

  if (unsatisfied.length === 0) return null;
  return (
    <Alert data-testid="preview-incomplete-read-alert" variant="warning">
      <TriangleAlert aria-hidden="true" className="size-4" />
      <AlertTitle>{m.agent_editors_could_not_verify_required_reads({}, { locale })}</AlertTitle>
      <AlertDescription className="flex flex-col gap-1.5">
        <p>{m.agent_editors_no_absence_claim_was_made_because_required_external({}, { locale })}</p>
        <ul className="flex list-disc flex-col gap-1 ps-4 text-small-body">
          {unsatisfied.map(item => (
            <li key={item.read_id}>
              <span className="font-medium text-fg">{item.read_id}</span>
              <span> — {item.reason}</span>
            </li>
          ))}
        </ul>
      </AlertDescription>
    </Alert>
  );
}

function PreviewToolCalls({ calls }: { calls: readonly OccurrenceToolCall[] }) {
  const locale = useLocale();

  if (calls.length === 0) return null;
  return (
    <div className="flex flex-col gap-1 border-t border-line-soft pt-3">
      <Eyebrow className="text-subtle">
        {m.agent_editors_audited_tool_calls({}, { locale })}
      </Eyebrow>
      <ul
        aria-label={m.agent_editors_preview_tool_calls({}, { locale })}
        className="flex flex-col divide-y divide-line-soft"
      >
        {calls.map(call => {
          const allowed = call.decision !== "denied";
          const failed = allowed && call.outcome === "error";
          const duration = checkInDurationLabel(call.duration_ms);
          return (
            <li className="flex flex-col gap-1 py-2" key={call.seq}>
              <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
                <span className="flex min-w-0 flex-1 items-baseline gap-1.5">
                  <span className="truncate text-small-body font-medium text-fg">
                    {toolLabel(call.tool_id)}
                  </span>
                  {call.mcp_server ? (
                    <span className="truncate text-eyebrow text-subtle">{call.mcp_server}</span>
                  ) : null}
                </span>
                <Pill size="xs" tone="neutral">
                  {call.access === "write"
                    ? m.agent_editors_change({}, { locale })
                    : m.agent_editors_read({}, { locale })}
                </Pill>
                <Pill size="xs" tone={allowed ? "neutral" : "destructive"}>
                  {allowed
                    ? m.agent_editors_allowed({}, { locale })
                    : call.deny_reason || m.agent_editors_blocked({}, { locale })}
                </Pill>
                {allowed ? (
                  <Pill size="xs" tone={failed ? "destructive" : "success"}>
                    {failed ? (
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
                {duration ? (
                  <span className="text-eyebrow text-subtle tabular-nums">{duration}</span>
                ) : null}
              </div>
              {call.error_code ? (
                <p className="text-eyebrow text-destructive">{call.error_code}</p>
              ) : null}
              {(call.matched_read_ids ?? []).length > 0 ? (
                <p className="text-eyebrow text-subtle">
                  {m.agent_editors_verified_required_read({}, { locale })}{" "}
                  <span className="text-fg-2">{(call.matched_read_ids ?? []).join(", ")}</span>
                </p>
              ) : null}
            </li>
          );
        })}
      </ul>
    </div>
  );
}

export interface CheckInReadPreviewCardProps {
  readPreview: ReadPreviewModel;
  readOnly: boolean;
  onCheckGates: () => void;
  onRunCheck: () => void;
}

function PreviewReadFinishedResult({
  label,
  occurrence,
  onReset,
}: {
  label?: string;
  occurrence: Extract<ReadPreviewModel["state"], { phase: "finished" }>["occurrence"];
  onReset: () => void;
}) {
  const locale = useLocale();

  const status = previewStatusPill(occurrence, locale);
  const proposals = occurrence.preview_proposals ?? [];
  return (
    <div
      className="flex flex-col gap-4 rounded-lg border border-line-soft bg-sunken p-4"
      data-testid="preview-read-result"
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span className="text-small-body font-medium text-fg-strong">
          {label
            ? m.agent_editors_preview_read_label({ label }, { locale })
            : m.agent_editors_preview_read({}, { locale })}
        </span>
        <div className="flex items-center gap-1.5">
          <Pill data-testid="preview-read-status-pill" size="xs" tone={status.tone}>
            {status.label}
          </Pill>
          <Pill size="xs" tone="neutral">
            <ShieldCheck aria-hidden="true" className="size-3" />
            {m.agent_editors_zero_writes({}, { locale })}
          </Pill>
          <Button
            aria-label={m.agent_editors_close_preview_result({}, { locale })}
            onClick={onReset}
            size="icon-xs"
            type="button"
            variant="quiet"
          >
            <X aria-hidden="true" className="size-3.5" />
          </Button>
        </div>
      </div>

      <PreviewUnsatisfiedAlert unsatisfied={occurrence.unsatisfied_reads ?? []} />
      <PreviewEvidenceList evidence={occurrence.read_evidence ?? []} />

      {occurrence.preview_summary ? (
        <div
          className="flex flex-col gap-1 border-t border-line-soft pt-3"
          data-testid="preview-read-summary"
        >
          <Eyebrow className="text-subtle">
            {m.agent_editors_preview_briefing_not_sent({}, { locale })}
          </Eyebrow>
          <p className="text-small-body font-medium text-fg">{occurrence.preview_summary.title}</p>
          <p className="text-small-body text-muted-foreground">{occurrence.preview_summary.body}</p>
        </div>
      ) : null}

      {proposals.length > 0 ? (
        <div
          className="flex flex-col gap-2 border-t border-line-soft pt-3"
          data-testid="preview-read-proposals"
        >
          <Eyebrow className="text-subtle">
            {m.agent_editors_draft_proposals_not_sent({}, { locale })}
          </Eyebrow>
          <ul className="flex flex-col gap-2">
            {proposals.map(proposal => (
              <li className="flex flex-col gap-0.5" key={`${proposal.title}:${proposal.body}`}>
                <span className="text-small-body font-medium text-fg">{proposal.title}</span>
                <span className="text-small-body text-muted-foreground">{proposal.body}</span>
              </li>
            ))}
          </ul>
        </div>
      ) : null}

      <PreviewToolCalls calls={occurrence.tool_calls ?? []} />
    </div>
  );
}

function PreviewReadPhaseBody({
  state,
  onReset,
}: {
  state: ReadPreviewModel["state"];
  onReset: () => void;
}) {
  const locale = useLocale();

  if (state.phase === "running") {
    return (
      <div
        className="flex items-center gap-2 rounded-md bg-sunken px-3.5 py-2.5 text-small-body text-muted-foreground"
        role="status"
      >
        <Spinner className="size-3.5" />
        <span>
          {state.label
            ? m.agent_editors_running_read_only_preview_for_label(
                { label: state.label },
                { locale }
              )
            : m.agent_editors_running_read_only_preview({}, { locale })}
        </span>
      </div>
    );
  }
  if (state.phase === "gated") {
    return (
      <Alert data-testid="preview-read-gated-alert" variant="warning">
        <TriangleAlert aria-hidden="true" className="size-4" />
        <AlertTitle>{m.agent_editors_preview_read_paused({}, { locale })}</AlertTitle>
        <AlertDescription>{state.sentence}</AlertDescription>
      </Alert>
    );
  }
  if (state.phase === "unavailable" || state.phase === "error") {
    return (
      <Alert data-testid="preview-read-error-alert" variant="destructive">
        <CircleAlert aria-hidden="true" className="size-4" />
        <AlertDescription>
          {state.phase === "unavailable"
            ? m.agent_editors_read_preview_isnt_available_on_this_runtime_yet({}, { locale })
            : state.message}
        </AlertDescription>
      </Alert>
    );
  }
  if (state.phase === "finished") {
    return (
      <PreviewReadFinishedResult
        label={state.label}
        occurrence={state.occurrence}
        onReset={onReset}
      />
    );
  }
  return null;
}

export function CheckInReadPreviewCard({
  readPreview,
  readOnly,
  onCheckGates,
  onRunCheck,
}: CheckInReadPreviewCardProps) {
  const locale = useLocale();

  const running = readPreview.state.phase === "running";

  return (
    <EditorCard className="gap-4">
      <div
        className="flex flex-wrap items-center justify-between gap-2"
        data-testid="test-and-verify-card"
      >
        <FieldHeader>
          <h3 className="text-item-title font-medium text-fg-strong">
            {m.agent_editors_test_verify({}, { locale })}
          </h3>
          <HelpTip label={m.agent_editors_about_preview_read({}, { locale })}>
            {m.agent_editors_runs_a_gateway_bound_read_only_preview_against({}, { locale })}
          </HelpTip>
        </FieldHeader>
      </div>

      <div className="flex flex-wrap items-center gap-2">
        <Button
          aria-busy={running || undefined}
          disabled={running}
          onClick={() => void readPreview.run()}
          size="sm"
          type="button"
        >
          <Eye aria-hidden="true" className="size-3.5" />
          {m.agent_editors_preview_read({}, { locale })}
        </Button>
        <Button onClick={onCheckGates} size="sm" type="button" variant="secondary">
          <SlidersHorizontal aria-hidden="true" className="size-3.5" />
          {m.agent_editors_check_gates({}, { locale })}
        </Button>
        <Button disabled={readOnly} onClick={onRunCheck} size="sm" type="button" variant="quiet">
          <Play aria-hidden="true" className="size-3.5" />
          {m.agent_editors_run_check({}, { locale })}
        </Button>
      </div>

      <PreviewReadPhaseBody onReset={readPreview.reset} state={readPreview.state} />
    </EditorCard>
  );
}
