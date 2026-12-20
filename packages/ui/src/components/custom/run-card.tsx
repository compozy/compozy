"use client";

import * as m from "@compozy/i18n/messages/ui_controls";
import { useLocale } from "@compozy/i18n/react";
import * as React from "react";

import { toneText, toneTint } from "../../lib/tone";
import { cn } from "../../lib/utils";
import { Surface } from "../surface";
import { MonoId } from "./mono-id";
import { Pill, type PillTone } from "./pill";
import { Time } from "./time";

export type RunCardStatus =
  | "pending"
  | "in_progress"
  | "needs_attention"
  | "completed"
  | "failed"
  | "canceled";

const RUN_STATUS_TONE: Record<RunCardStatus, PillTone> = {
  pending: "neutral",
  in_progress: "info",
  needs_attention: "warning",
  completed: "success",
  failed: "destructive",
  canceled: "neutral",
};

const RUN_STATUS_LABEL = {
  pending: m.ui_controls_pending,
  in_progress: m.ui_controls_running,
  needs_attention: m.ui_controls_needs_attention,
  completed: m.ui_controls_completed,
  failed: m.ui_controls_failed,
  canceled: m.ui_controls_canceled,
} satisfies Record<RunCardStatus, () => string>;

export type RunCardWarningTone = "warning" | "destructive";

export interface RunCardWarning {
  tone: RunCardWarningTone;
  message: React.ReactNode;
}

export interface RunCardProps extends Omit<React.ComponentProps<"div">, "title"> {
  /** Run lifecycle status; resolves the pill tone + label via the internal dictionary. */
  status: RunCardStatus;
  /** Run identifier rendered as a `<MonoId>`. */
  runId: string;
  /** Optional context (e.g. "session 42 · agent claude") rendered next to the run id. */
  sessionInfo?: React.ReactNode;
  /** Optional attempt counter (1-based). Rendered as `attempt 3` when present. */
  attempt?: number;
  /** Optional inline warning rendered after the meta row. */
  warning?: RunCardWarning;
  /** Channel name (CLI, web, scheduler, …). */
  channel?: React.ReactNode;
  /** ISO timestamp of when the run entered the queue. */
  queuedAt?: string;
  /** ISO timestamp of when the run started executing. */
  startedAt?: string;
  /** Pre-formatted elapsed string (e.g. `"3m 42s"`). Reuse `formatDuration` upstream. */
  elapsed?: React.ReactNode;
}

const PLACEHOLDER = "—";

function RunCard({
  status,
  runId,
  sessionInfo,
  attempt,
  warning,
  channel,
  queuedAt,
  startedAt,
  elapsed,
  className,
  ...props
}: RunCardProps) {
  const locale = useLocale();
  const tone = RUN_STATUS_TONE[status];
  const statusLabel = RUN_STATUS_LABEL[status]({}, { locale });
  return (
    <Surface
      data-slot="run-card"
      data-status={status}
      className={cn("@container/run-card flex flex-col gap-3", className)}
      {...props}
    >
      <header
        data-slot="run-card-pills"
        className="flex flex-wrap items-center gap-2 text-form-label text-muted-foreground"
      >
        <Pill data-slot="run-card-status" tone={tone}>
          {statusLabel}
        </Pill>
        <MonoId data-slot="run-card-id" value={runId} />
        {sessionInfo ? (
          <span
            data-slot="run-card-session-info"
            className="min-w-0 truncate text-muted-foreground"
          >
            {sessionInfo}
          </span>
        ) : null}
        {typeof attempt === "number" ? (
          <span data-slot="run-card-attempt" className="text-muted-foreground tabular-nums">
            {m.ui_controls_attempt({}, { locale })} {attempt.toLocaleString(locale)}
          </span>
        ) : null}
      </header>
      {warning ? (
        <div
          data-slot="run-card-warning"
          data-tone={warning.tone}
          className={cn(
            "rounded-md px-3 py-2 text-form-input",
            toneTint(warning.tone),
            toneText(warning.tone)
          )}
          role="status"
        >
          {warning.message}
        </div>
      ) : null}
      <div data-slot="run-card-grid" className="grid grid-cols-2 gap-3 @md/run-card:grid-cols-4">
        <RunCardStat
          label={m.ui_controls_channel({}, { locale })}
          value={channel ?? PLACEHOLDER}
          slot="channel"
        />
        <RunCardStat
          label={m.ui_controls_queued({}, { locale })}
          value={queuedAt ? <Time iso={queuedAt} mode="relative" /> : PLACEHOLDER}
          slot="queued"
        />
        <RunCardStat
          label={m.ui_controls_started({}, { locale })}
          value={startedAt ? <Time iso={startedAt} mode="relative" /> : PLACEHOLDER}
          slot="started"
        />
        <RunCardStat
          label={m.ui_controls_elapsed({}, { locale })}
          value={elapsed ?? PLACEHOLDER}
          slot="elapsed"
        />
      </div>
    </Surface>
  );
}

function RunCardStat({
  label,
  value,
  slot,
}: {
  label: string;
  value: React.ReactNode;
  slot: string;
}) {
  return (
    <div data-slot={`run-card-${slot}`} className="flex min-w-0 flex-col gap-1">
      <span
        data-slot={`run-card-${slot}-label`}
        className="text-form-label font-medium text-muted-foreground"
      >
        {label}
      </span>
      <span
        data-slot={`run-card-${slot}-value`}
        className="min-w-0 truncate text-form-input text-fg"
      >
        {value}
      </span>
    </div>
  );
}

export { RunCard, RUN_STATUS_TONE, RUN_STATUS_LABEL };
