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

import type { ProgressNode, ProgressSegment } from "../types";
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

type ProgressProps = ProgressNode["props"];
type MeterState = "ok" | "warn" | "limit";

interface MeterSegment {
  label: string;
  value: number;
  color: string;
}

interface MeterModel {
  clean: MeterSegment[];
  sum: number;
  cap: number;
  threshold: number;
  state: MeterState;
  scale: number;
  pct: number;
}

function meterModel(
  segments: readonly ProgressSegment[],
  total: number | undefined,
  warnAt: number | undefined
): MeterModel {
  const clean = segments.map((seg, i) => ({
    label: seg.label,
    value: isFiniteNumber(seg.value) ? Math.max(0, seg.value) : 0,
    color: toneColorVar(seg.tone) ?? VIZ_INK_RAMP[i % VIZ_INK_RAMP.length]!,
  }));
  const sum = clean.reduce((acc, s) => acc + s.value, 0);
  const cap = isFiniteNumber(total) && total > 0 ? total : Math.max(sum, 1);
  const ratio = sum / cap;
  const threshold = normalizeWarnThreshold(warnAt);
  const state: MeterState = ratio >= 1 ? "limit" : ratio >= threshold ? "warn" : "ok";
  return {
    clean,
    sum,
    cap,
    threshold,
    state,
    scale: Math.max(cap, sum, 1),
    pct: Math.round(ratio * 100),
  };
}

const METER_BADGE_CLASS: Record<MeterState, string> = {
  limit: "bg-destructive-tint text-destructive",
  warn: "bg-warning-tint text-warning",
  ok: "bg-surface-2/80 text-muted-foreground",
};

function MeterStatusBadge({ state, pct }: { state: MeterState; pct: number }) {
  return (
    <span
      className={cn(
        "inline-flex items-center gap-1.5 rounded-xxs px-2 py-0.5 text-badge font-medium",
        METER_BADGE_CLASS[state]
      )}
    >
      {state !== "ok" ? (
        <span
          aria-hidden="true"
          className={cn(
            "size-1.5 rounded-full",
            state === "limit" ? "bg-destructive" : "bg-warning"
          )}
        />
      ) : null}
      <span>{state === "limit" ? `Limit reached · ${pct}%` : `${pct}% used`}</span>
    </span>
  );
}

function LegendItem({
  seg,
  share,
  value,
  dim,
  onActivate,
}: {
  seg: MeterSegment;
  share: number;
  value: string;
  dim: boolean;
  onActivate: (label: string | null) => void;
}) {
  return (
    <button
      className={cn(
        "inline-flex cursor-pointer items-center gap-1.5 bg-transparent p-0 text-meta transition-opacity duration-150 focus-visible:shadow-focus-ring focus-visible:outline-none",
        dim && "opacity-40"
      )}
      onBlur={() => onActivate(null)}
      onFocus={() => onActivate(seg.label)}
      onPointerEnter={() => onActivate(seg.label)}
      type="button"
    >
      <span
        aria-hidden="true"
        className="size-2 shrink-0 rounded-[2px]"
        style={{ background: seg.color }}
      />
      <span className="text-muted-foreground">{seg.label}</span>
      <span className="font-medium text-fg">{value}</span>
      <span className="text-transcript-caption text-subtle">{formatSharePercent(share)}</span>
    </button>
  );
}

/** Segmented usage meter (AffectUI `usage-meter-clean.tsx` port). */
function SegmentedMeter({
  segments,
  label,
  caption,
  total,
  unit,
  format = "number",
  warnAt,
}: Omit<ProgressProps, "segments"> & { segments: readonly ProgressSegment[] }) {
  const [activeSeg, setActiveSeg] = useState<string | null>(null);
  const { clean, sum, cap, threshold, state, scale, pct } = meterModel(segments, total, warnAt);
  const fmt = (n: number) => safeFormat(v => formatMetricValue(v, format, { unit }), n);
  const showWarnMarker = warnAt !== undefined && threshold > 0 && threshold < 1 && cap >= sum;

  return (
    <div
      className="flex min-w-0 flex-col gap-3 tabular-nums"
      data-slot="component-block-progress-segmented"
      data-state={state}
      onPointerLeave={() => setActiveSeg(null)}
    >
      <div className="flex flex-wrap items-baseline justify-between gap-2">
        <div className="min-w-0">
          {label ? <div className="text-meta font-medium text-fg">{label}</div> : null}
          <div className="mt-0.5 flex flex-wrap items-baseline gap-1.5">
            <span className="text-metric leading-7 font-medium text-fg-strong">{fmt(sum)}</span>
            <span className="text-meta text-subtle">of {fmt(cap)}</span>
          </div>
        </div>
        <MeterStatusBadge pct={pct} state={state} />
      </div>

      {/* Segmented track with 80% warn marker when applicable */}
      <div className="relative">
        <meter
          aria-label={label ?? "Usage meter"}
          aria-valuetext={`${fmt(sum)} of ${fmt(cap)}`}
          className="sr-only"
          max={cap}
          min={0}
          value={Math.min(sum, cap)}
        />
        <div
          aria-hidden="true"
          className="flex h-2 w-full gap-0.5 overflow-hidden rounded-full bg-surface-2"
        >
          {clean.map(seg => {
            const widthPct = (seg.value / scale) * 100;
            if (widthPct <= 0.1) return null;
            return (
              <span
                className={cn(
                  "h-full min-w-[3px] cursor-pointer transition-opacity duration-150 first:rounded-l-full last:rounded-r-full",
                  activeSeg !== null && activeSeg !== seg.label && "opacity-30"
                )}
                key={seg.label}
                onPointerEnter={() => setActiveSeg(seg.label)}
                style={{ width: `${widthPct}%`, background: seg.color }}
              />
            );
          })}
        </div>
        {showWarnMarker ? (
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
        {clean.map(seg => (
          <LegendItem
            dim={activeSeg !== null && activeSeg !== seg.label}
            key={seg.label}
            onActivate={setActiveSeg}
            seg={seg}
            share={sum > 0 ? (seg.value / sum) * 100 : 0}
            value={fmt(seg.value)}
          />
        ))}
      </div>

      {caption ? <p className="m-0 text-meta leading-4 text-subtle">{caption}</p> : null}
    </div>
  );
}

function IndeterminateProgress({ label, caption }: Pick<ProgressProps, "label" | "caption">) {
  return (
    <div className="flex flex-col gap-1.5" data-slot="component-block-progress-indeterminate">
      <div className="flex items-baseline justify-between gap-2">
        <span className="min-w-0 truncate text-meta font-medium text-fg">
          {label ?? "Working…"}
        </span>
        <span className="shrink-0 text-meta text-subtle tabular-nums">In progress</span>
      </div>
      <progress aria-label={label ?? "In progress"} className="sr-only" />
      <div
        aria-hidden="true"
        className="tcb-indeterminate-track relative h-1.5 w-full overflow-hidden rounded-full bg-surface-2"
      />
      {caption ? <p className="m-0 text-meta leading-4 text-subtle">{caption}</p> : null}
    </div>
  );
}

type ProgressTone = NonNullable<ProgressProps["tone"]>;

function effectiveToneFor(clamped: number, warnAt: number | undefined, tone: ProgressTone) {
  if (warnAt === undefined) return tone;
  if (clamped >= 1) return "danger";
  return clamped >= normalizeWarnThreshold(warnAt) ? "warning" : tone;
}

interface DeterminateProps {
  clamped: number;
  percent: number;
  tone: ProgressTone;
  label?: string;
  caption?: string;
}

const RING_SIZE = 48;
const RING_RADIUS = 19;

function RingArc({ clamped, stroke }: { clamped: number; stroke: string }) {
  if (clamped >= 0.999) {
    return (
      <circle
        cx={RING_SIZE / 2}
        cy={RING_SIZE / 2}
        r={RING_RADIUS}
        stroke={stroke}
        strokeWidth="4"
      />
    );
  }
  if (clamped <= 0) return null;
  return (
    <path
      d={ringArcPath(0, clamped, RING_RADIUS, RING_SIZE / 2)}
      stroke={stroke}
      strokeLinecap="round"
      strokeWidth="4"
    />
  );
}

/** Ring variant (AffectUI `project-card-clean.tsx` `arc()`). */
function RingProgress({ clamped, percent, tone, label, caption }: DeterminateProps) {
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
          viewBox={`0 0 ${RING_SIZE} ${RING_SIZE}`}
        >
          <circle
            cx={RING_SIZE / 2}
            cy={RING_SIZE / 2}
            r={RING_RADIUS}
            stroke="var(--color-viz-grid)"
            strokeWidth="4"
          />
          <RingArc clamped={clamped} stroke={toneColorVar(tone) ?? "var(--color-fg)"} />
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

/** Determinate single-bar progress. */
function BarProgress({ percent, tone, label, caption }: DeterminateProps) {
  return (
    <div className="flex flex-col gap-1.5">
      <Progress
        className={cn(
          "gap-y-1.5 [&_[data-slot=progress-indicator]]:rounded-full [&_[data-slot=progress-indicator]]:transition-[width] [&_[data-slot=progress-indicator]]:duration-700 [&_[data-slot=progress-indicator]]:ease-out motion-reduce:[&_[data-slot=progress-indicator]]:transition-none",
          tone === "neutral" && "[&_[data-slot=progress-indicator]]:bg-fg/75"
        )}
        tone={tone === "danger" ? "destructive" : tone}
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

export function ProgressMeterView(props: ProgressProps) {
  const { value, segments, tone = "neutral", variant = "bar", warnAt } = props;

  if (segments && segments.length > 0) return <SegmentedMeter {...props} segments={segments} />;
  if (value === null || !isFiniteNumber(value)) {
    return <IndeterminateProgress caption={props.caption} label={props.label} />;
  }

  const clamped = Math.max(0, Math.min(1, value));
  const determinate: DeterminateProps = {
    clamped,
    percent: Math.round(clamped * 100),
    tone: effectiveToneFor(clamped, warnAt, tone),
    label: props.label,
    caption: props.caption,
  };
  if (variant === "ring") return <RingProgress {...determinate} />;
  return <BarProgress {...determinate} />;
}
