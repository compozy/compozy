/**
 * Ported from the affectUI component "agent-monitor" (clean style).
 * Copyright of the original design: affectUI. Used with permission of the licence owner.
 */
"use client";

import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/ui_run_charts";
import { useLocale } from "@compozy/i18n/react";
import type { ReactNode } from "react";

import { cn } from "../../../lib/utils";
import { formatChartLength } from "./shared/format";

export type RunMonitorState = "work" | "wait" | "attention" | "failed" | "done" | "idle";

export interface RunMonitorStep {
  id: string;
  label: string;
  /**
   * Length in milliseconds. The open step gets its length from the clock of the caller. An `unknown`
   * step has none.
   */
  length?: number;
  /** `unknown` has no recorded result, so nobody knows when it ended. */
  state: "open" | "done" | "failed" | "unknown";
}

export interface RunMonitorProps {
  /** Accessible name of the card. */
  title: string;
  state: RunMonitorState;
  /** Word of the state, for example "Working". */
  stateLabel: string;
  /** What happens now, or the last result. */
  line: string;
  /** Icon of the current step. */
  icon?: ReactNode;
  /** Time in this state, in milliseconds. */
  elapsed?: number;
  steps?: readonly RunMonitorStep[];
  /** Controls and short facts at the end of the card. */
  footer?: ReactNode;
  className?: string;
}

const TAG_CLASS: Record<RunMonitorState, string> = {
  work: "bg-brand-tint text-brand",
  wait: "bg-surface-2 text-muted-foreground",
  attention: "bg-attn-tint text-attn",
  failed: "bg-destructive-tint text-destructive",
  done: "bg-success-tint text-success",
  idle: "bg-surface-2 text-muted-foreground",
};

function stepClass(step: RunMonitorStep, state: RunMonitorState): string {
  if (step.state === "failed") return "bg-destructive/60";
  if (step.state === "open" && state === "work") {
    return "relative overflow-hidden bg-brand/40 progress-glint";
  }
  return state === "done" && step.state !== "unknown" ? "bg-success/40" : "bg-line-strong";
}

function stepText({ label, length = 0, state }: RunMonitorStep, locale: Locale): string {
  if (state === "unknown") return m.ui_run_charts_step_name_unknown({ label }, { locale });
  const facts = { label, length: formatChartLength(length, locale) };
  return state === "failed"
    ? m.ui_run_charts_step_name_failed(facts, { locale })
    : m.ui_run_charts_step_name(facts, { locale });
}

/** One worker at a glance: its state, what it does now, and how long each step took. */
export function RunMonitor({
  title,
  state,
  stateLabel,
  line,
  icon,
  elapsed,
  steps = [],
  footer,
  className,
}: RunMonitorProps) {
  const locale = useLocale();
  const quiet = state === "idle" || state === "wait";
  return (
    <section
      aria-label={title}
      className={cn(
        "flex min-w-0 flex-col gap-2.5 rounded-lg bg-card p-3.5 shadow-card",
        className
      )}
      data-slot="run-monitor"
      data-state={state}
    >
      <span
        className={cn(
          "inline-flex h-4.5 items-center gap-1.5 self-start rounded-xs px-1.5 text-micro font-medium",
          TAG_CLASS[state]
        )}
      >
        <span
          aria-hidden="true"
          className={cn(
            "size-1.5 rounded-xxs bg-current",
            (state === "work" || state === "attention") &&
              "animate-pulse motion-reduce:animate-none"
          )}
        />
        {stateLabel}
      </span>
      <p
        className={cn(
          "m-0 flex min-h-9 min-w-0 items-center gap-2 rounded-md px-2.5 py-1.5 text-meta",
          state === "attention" ? "bg-attn-tint" : "bg-surface-2"
        )}
      >
        {icon ? (
          <span
            aria-hidden="true"
            className="-ml-1 grid size-6 shrink-0 place-items-center rounded-sm bg-card text-fg-2 shadow-card [&>svg]:size-3.5"
          >
            {icon}
          </span>
        ) : null}
        <span
          className={cn(
            "line-clamp-2 min-w-0 flex-1 wrap-anywhere",
            quiet ? "text-muted-foreground" : "font-medium text-fg-strong"
          )}
          title={line}
        >
          {line}
        </span>
        {elapsed === undefined ? null : (
          <span className="shrink-0 text-muted-foreground tabular-nums">
            {formatChartLength(elapsed, locale)}
          </span>
        )}
      </p>
      {steps.length > 0 ? (
        <ol
          aria-label={m.ui_run_charts_steps_label({}, { locale })}
          className="m-0 my-0.5 flex h-1.5 list-none gap-0.5 p-0"
        >
          {steps.map(step => {
            const text = stepText(step, locale);
            return (
              <li
                className={cn("min-w-0.5 basis-0 rounded-xxs", stepClass(step, state))}
                data-state={step.state}
                key={step.id}
                style={{ flexGrow: Math.max(1, step.length ?? 0) }}
                title={text}
              >
                <span className="sr-only">{text}</span>
              </li>
            );
          })}
        </ol>
      ) : null}
      {footer ? <div className="flex min-w-0 flex-wrap items-center gap-2">{footer}</div> : null}
    </section>
  );
}
