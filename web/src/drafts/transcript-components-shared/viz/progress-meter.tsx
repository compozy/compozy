/**
 * AffectUI `usage-meter-clean.tsx` + `project-card-clean.tsx` ring port for `ProgressNode`.
 *
 * Supports:
 * - Segmented meters (`segments`, `total`, `unit`, `format`, `warnAt` 80% amber dot / 100% "Limit reached")
 *   with hover cross-highlighting between bar segments and category breakdown items.
 * - Ring progress (`variant="ring"`) using `ringArcPath`.
 * - Determinate single-bar (`value: 0..1`) and indeterminate glint (`value: null`).
 * Zero count-from-zero animation on first render; uses CompozyOS tokens only.
 */
import { useState } from "react";

import { Progress, ProgressLabel, ProgressValue, cn } from "@compozy/ui";

import type { ProgressNode } from "../types";
import { ringArcPath } from "./chart-helpers";
import {
  VIZ_INK_RAMP,
  formatMetricValue,
  formatSharePercent,
  isFiniteNumber,
  safeFormat,
  toneColorVar,
} from "./format";

function normalizeWarnThreshold(warnAt?: number): number {
  if (!isFiniteNumber(warnAt) || warnAt <= 0) return 0.8;
  return warnAt > 1 ? warnAt / 100 : warnAt;
}

export function ProgressMeterView({
  value,
  label,
  caption,
  tone = "neutral",
  segments,
  total,
  unit,
  format = "number",
  variant = "bar",
  warnAt,
}: ProgressNode["props"]) {
  const [activeSeg, setActiveSeg] = useState<string | null>(null);

  // 1. Segmented usage meter (AffectUI `usage-meter-clean.tsx` port)
  if (segments && segments.length > 0) {
    const clean = segments.map((seg, i) => ({
      label: seg.label,
      value: isFiniteNumber(seg.value) ? Math.max(0, seg.value) : 0,
      color: toneColorVar(seg.tone) ?? VIZ_INK_RAMP[i % VIZ_INK_RAMP.length]!,
    }));
    const sum = clean.reduce((acc, s) => acc + s.value, 0);
    const cap = isFiniteNumber(total) && total > 0 ? total : Math.max(sum, 1);
    const ratio = sum / cap;
    const threshold = normalizeWarnThreshold(warnAt);
    const meterState: "ok" | "warn" | "limit" =
      ratio >= 1 ? "limit" : ratio >= threshold ? "warn" : "ok";
    const scale = Math.max(cap, sum, 1);
    const pct = Math.round(ratio * 100);
    const fmt = (n: number) => safeFormat(v => formatMetricValue(v, format, { unit }), n);

    return (
      <div
        className="flex min-w-0 flex-col gap-3 tabular-nums"
        data-slot="component-block-progress-segmented"
        data-state={meterState}
        onPointerLeave={() => setActiveSeg(null)}
      >
        <div className="flex flex-wrap items-baseline justify-between gap-2">
          <div className="min-w-0">
            {label ? (
              <div className="text-meta font-medium text-fg">{label}</div>
            ) : null}
            <div className="mt-0.5 flex flex-wrap items-baseline gap-1.5">
              <span className="text-metric leading-7 font-medium text-fg-strong">{fmt(sum)}</span>
              <span className="text-meta text-subtle">of {fmt(cap)}</span>
            </div>
          </div>

          <span
            className={cn(
              "inline-flex items-center gap-1.5 rounded-xxs px-2 py-0.5 text-badge font-medium",
              meterState === "limit"
                ? "bg-destructive-tint text-destructive"
                : meterState === "warn"
                  ? "bg-warning-tint text-warning"
                  : "bg-surface-2/80 text-muted-foreground"
            )}
          >
            {meterState !== "ok" ? (
              <span
                aria-hidden="true"
                className={cn(
                  "size-1.5 rounded-full",
                  meterState === "limit" ? "bg-destructive" : "bg-warning"
                )}
              />
            ) : null}
            <span>
              {meterState === "limit"
                ? `Limit reached · ${pct}%`
                : `${pct}% used`}
            </span>
          </span>
        </div>

        {/* Segmented track with 80% warn marker when applicable */}
        <div className="relative">
          <div
            aria-label={label ?? "Usage meter"}
            aria-valuemax={cap}
            aria-valuemin={0}
            aria-valuenow={Math.min(sum, cap)}
            aria-valuetext={`${fmt(sum)} of ${fmt(cap)}`}
            className="flex h-2 w-full gap-0.5 overflow-hidden rounded-full bg-surface-2"
            role="meter"
          >
            {clean.map(seg => {
              const widthPct = (seg.value / scale) * 100;
              if (widthPct <= 0.1) return null;
              const isActive = activeSeg === seg.label;
              const isDim = activeSeg !== null && !isActive;
              return (
                <span
                  className={cn(
                    "h-full min-w-[3px] cursor-pointer transition-opacity duration-150 first:rounded-l-full last:rounded-r-full",
                    isDim && "opacity-30"
                  )}
                  key={seg.label}
                  onPointerEnter={() => setActiveSeg(seg.label)}
                  style={{ width: `${widthPct}%`, background: seg.color }}
                />
              );
            })}
          </div>
          {warnAt !== undefined && threshold > 0 && threshold < 1 && cap >= sum ? (
            <span
              aria-hidden="true"
              className="pointer-events-none absolute -top-0.5 -bottom-0.5 w-px bg-warning/75"
              style={{ left: `${threshold * 100}%` }}
              title={`Warning threshold (${Math.round(threshold * 100)}%)`}
            />
          ) : null}
        </div>

        {/* Category breakdown strip */}
        <div className="flex flex-wrap items-center gap-x-4 gap-y-1.5">
          {clean.map(seg => {
            const share = sum > 0 ? (seg.value / sum) * 100 : 0;
            const isActive = activeSeg === seg.label;
            const isDim = activeSeg !== null && !isActive;
            return (
              <button
                className={cn(
                  "inline-flex cursor-pointer items-center gap-1.5 bg-transparent p-0 text-meta transition-opacity duration-150 focus-visible:shadow-focus-ring focus-visible:outline-none",
                  isDim && "opacity-40"
                )}
                key={seg.label}
                onBlur={() => setActiveSeg(null)}
                onFocus={() => setActiveSeg(seg.label)}
                onPointerEnter={() => setActiveSeg(seg.label)}
                type="button"
              >
                <span
                  aria-hidden="true"
                  className="size-2 shrink-0 rounded-[2px]"
                  style={{ background: seg.color }}
                />
                <span className="text-muted-foreground">{seg.label}</span>
                <span className="font-medium text-fg">{fmt(seg.value)}</span>
                <span className="text-transcript-caption text-subtle">
                  {formatSharePercent(share)}
                </span>
              </button>
            );
          })}
        </div>

        {caption ? (
          <p className="m-0 text-meta leading-4 text-subtle">{caption}</p>
        ) : null}
      </div>
    );
  }

  // 2. Indeterminate progress
  const isIndeterminate = value === null || !isFiniteNumber(value);
  if (isIndeterminate) {
    return (
      <div className="flex flex-col gap-1.5" data-slot="component-block-progress-indeterminate">
        <div className="flex items-baseline justify-between gap-2">
          <span className="min-w-0 truncate text-meta font-medium text-fg">
            {label ?? "Working…"}
          </span>
          <span className="shrink-0 text-meta text-subtle tabular-nums">In progress</span>
        </div>
        <div
          aria-label={label ?? "In progress"}
          className="tcb-indeterminate-track relative h-1.5 w-full overflow-hidden rounded-full bg-surface-2"
          role="progressbar"
        />
        {caption ? <p className="m-0 text-meta leading-4 text-subtle">{caption}</p> : null}
      </div>
    );
  }

  const clamped = Math.max(0, Math.min(1, value));
  const percent = Math.round(clamped * 100);
  const threshold = warnAt !== undefined ? normalizeWarnThreshold(warnAt) : null;
  const effectiveTone =
    threshold !== null && clamped >= 1
      ? "danger"
      : threshold !== null && clamped >= threshold
        ? "warning"
        : tone;

  // 3. Ring variant (AffectUI `project-card-clean.tsx` `arc()`)
  if (variant === "ring") {
    const stroke = toneColorVar(effectiveTone) ?? "var(--color-fg)";
    const SIZE = 48;
    const R = 19;
    return (
      <div
        className="flex items-center gap-3.5 tabular-nums"
        data-slot="component-block-progress-ring"
      >
        <div className="relative flex size-12 shrink-0 items-center justify-center">
          <svg
            aria-hidden="true"
            className="size-full"
            fill="none"
            viewBox={`0 0 ${SIZE} ${SIZE}`}
          >
            <circle
              cx={SIZE / 2}
              cy={SIZE / 2}
              r={R}
              stroke="var(--color-viz-grid)"
              strokeWidth="4"
            />
            {clamped >= 0.999 ? (
              <circle cx={SIZE / 2} cy={SIZE / 2} r={R} stroke={stroke} strokeWidth="4" />
            ) : clamped > 0 ? (
              <path
                d={ringArcPath(0, clamped, R, SIZE / 2)}
                stroke={stroke}
                strokeLinecap="round"
                strokeWidth="4"
              />
            ) : null}
          </svg>
          <span className="absolute text-count font-medium text-fg-strong">{percent}%</span>
        </div>
        <div className="min-w-0 flex-1">
          {label ? (
            <div className="truncate text-small-body leading-5 font-medium text-fg-strong">
              {label}
            </div>
          ) : null}
          {caption ? (
            <div className="truncate text-meta leading-4 text-muted-foreground">{caption}</div>
          ) : null}
        </div>
      </div>
    );
  }

  // 4. Determinate single-bar progress
  const progressTone = effectiveTone === "danger" ? "destructive" : effectiveTone;
  return (
    <div className="flex flex-col gap-1.5">
      <Progress
        className={cn(
          "gap-y-1.5 [&_[data-slot=progress-indicator]]:rounded-full [&_[data-slot=progress-indicator]]:transition-[width] [&_[data-slot=progress-indicator]]:duration-700 [&_[data-slot=progress-indicator]]:ease-out motion-reduce:[&_[data-slot=progress-indicator]]:transition-none",
          effectiveTone === "neutral" && "[&_[data-slot=progress-indicator]]:bg-fg/75"
        )}
        tone={progressTone}
        value={percent}
      >
        {label ? (
          <ProgressLabel className="min-w-0 truncate text-meta font-medium text-fg">
            {label}
          </ProgressLabel>
        ) : null}
        <ProgressValue className="text-meta text-muted-foreground tabular-nums">
          {() => `${percent}%`}
        </ProgressValue>
      </Progress>
      {caption ? <p className="m-0 text-meta leading-4 text-subtle">{caption}</p> : null}
    </div>
  );
}
