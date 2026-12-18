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

function previewStatusPill(occurrence: AgentInstanceOccurrence): { label: string; tone: PillTone } {
  const unsatisfied = occurrence.unsatisfied_reads ?? [];
  if (occurrence.read_status === "incomplete_read" || unsatisfied.length > 0) {
    return { label: "Incomplete read", tone: "warning" };
  }
  if (occurrence.read_status === "failed" || occurrence.result === "failed") {
    return { label: "Failed", tone: "destructive" };
  }
  if (occurrence.read_status === "skipped" || occurrence.result === "skipped") {
    return { label: "Skipped", tone: "neutral" };
  }
  return { label: "Verified clean", tone: "success" };
}

function formatDuration(ms: number): string {
  if (!ms || ms < 0) return "";
  return ms < 1000 ? `${ms} ms` : `${(ms / 1000).toFixed(1)} s`;
}

function toolLabel(toolId: string): string {
  return (toolId.split("__").at(-1) ?? toolId).replace(/_/g, " ");
}

function PreviewEvidenceList({ evidence }: { evidence: readonly ReadEvidence[] }) {
  if (evidence.length === 0) return null;
  return (
    <div className="flex flex-col gap-2">
      <Eyebrow className="text-subtle">Read evidence</Eyebrow>
      <ul aria-label="Read evidence" className="flex flex-col gap-2">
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
                    Complete read
                  </>
                ) : (
                  "Partial read"
                )}
              </Pill>
            </div>
            <p className="text-small-body text-fg-2">{item.summary}</p>
            {item.baseline_ref ? (
              <span className="text-eyebrow text-subtle">Baseline: {item.baseline_ref}</span>
            ) : null}
          </li>
        ))}
      </ul>
    </div>
  );
}

function PreviewUnsatisfiedAlert({ unsatisfied }: { unsatisfied: readonly UnsatisfiedRead[] }) {
  if (unsatisfied.length === 0) return null;
  return (
    <Alert data-testid="preview-incomplete-read-alert" variant="warning">
      <TriangleAlert aria-hidden="true" className="size-4" />
      <AlertTitle>Could not verify required reads</AlertTitle>
      <AlertDescription className="flex flex-col gap-1.5">
        <p>No absence claim was made because required external reads were incomplete:</p>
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
  if (calls.length === 0) return null;
  return (
    <div className="flex flex-col gap-1 border-t border-line-soft pt-3">
      <Eyebrow className="text-subtle">Audited tool calls</Eyebrow>
      <ul aria-label="Preview tool calls" className="flex flex-col divide-y divide-line-soft">
        {calls.map(call => {
          const allowed = call.decision !== "denied";
          const failed = allowed && call.outcome === "error";
          const duration = formatDuration(call.duration_ms);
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
                  {call.access === "write" ? "Change" : "Read"}
                </Pill>
                <Pill size="xs" tone={allowed ? "neutral" : "destructive"}>
                  {allowed ? "Allowed" : call.deny_reason || "Blocked"}
                </Pill>
                {allowed ? (
                  <Pill size="xs" tone={failed ? "destructive" : "success"}>
                    {failed ? (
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
                {duration ? (
                  <span className="text-eyebrow text-subtle tabular-nums">{duration}</span>
                ) : null}
              </div>
              {call.error_code ? (
                <p className="text-eyebrow text-destructive">{call.error_code}</p>
              ) : null}
              {(call.matched_read_ids ?? []).length > 0 ? (
                <p className="text-eyebrow text-subtle">
                  Verified required read:{" "}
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
  const status = previewStatusPill(occurrence);
  const proposals = occurrence.preview_proposals ?? [];
  return (
    <div
      className="flex flex-col gap-4 rounded-lg border border-line-soft bg-sunken p-4"
      data-testid="preview-read-result"
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span className="text-small-body font-medium text-fg-strong">
          {label ? `Preview read · ${label}` : "Preview read"}
        </span>
        <div className="flex items-center gap-1.5">
          <Pill data-testid="preview-read-status-pill" size="xs" tone={status.tone}>
            {status.label}
          </Pill>
          <Pill size="xs" tone="neutral">
            <ShieldCheck aria-hidden="true" className="size-3" />
            Zero writes
          </Pill>
          <Button
            aria-label="Close preview result"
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
          <Eyebrow className="text-subtle">Preview briefing (not sent)</Eyebrow>
          <p className="text-small-body font-medium text-fg">{occurrence.preview_summary.title}</p>
          <p className="text-small-body text-muted-foreground">{occurrence.preview_summary.body}</p>
        </div>
      ) : null}

      {proposals.length > 0 ? (
        <div
          className="flex flex-col gap-2 border-t border-line-soft pt-3"
          data-testid="preview-read-proposals"
        >
          <Eyebrow className="text-subtle">Draft proposals (not sent)</Eyebrow>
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
  if (state.phase === "running") {
    return (
      <div
        className="flex items-center gap-2 rounded-md bg-sunken px-3.5 py-2.5 text-small-body text-muted-foreground"
        role="status"
      >
        <Spinner className="size-3.5" />
        <span>
          {state.label
            ? `Running read-only preview for ${state.label}…`
            : "Running read-only preview…"}
        </span>
      </div>
    );
  }
  if (state.phase === "gated") {
    return (
      <Alert data-testid="preview-read-gated-alert" variant="warning">
        <TriangleAlert aria-hidden="true" className="size-4" />
        <AlertTitle>Preview read paused</AlertTitle>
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
            ? "Read preview isn't available on this runtime yet."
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
  const running = readPreview.state.phase === "running";

  return (
    <EditorCard className="gap-4">
      <div
        className="flex flex-wrap items-center justify-between gap-2"
        data-testid="test-and-verify-card"
      >
        <FieldHeader>
          <h3 className="text-item-title font-medium text-fg-strong">Test &amp; verify</h3>
          <HelpTip label="About Preview read">
            Runs a gateway-bound read-only preview against connected apps without sending messages,
            performing writes, or updating schedule state.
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
          Preview read
        </Button>
        <Button onClick={onCheckGates} size="sm" type="button" variant="secondary">
          <SlidersHorizontal aria-hidden="true" className="size-3.5" />
          Check gates
        </Button>
        <Button disabled={readOnly} onClick={onRunCheck} size="sm" type="button" variant="quiet">
          <Play aria-hidden="true" className="size-3.5" />
          Run check
        </Button>
      </div>

      <PreviewReadPhaseBody onReset={readPreview.reset} state={readPreview.state} />
    </EditorCard>
  );
}
