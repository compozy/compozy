import * as m from "@compozy/i18n/messages/ui_content";
import { useLocale } from "@compozy/i18n/react";
/**
 * `progress`: a determinate bar, a ring, a segmented meter (`segments`, values sum ≤ 1), or an
 * indeterminate glint (`value: null`). `warnAt` turns the meter to the warning tone at or above
 * the threshold and to "Limit reached" at 1. Ported from AffectUI `usage-meter-clean.tsx` and
 * `project-card-clean.tsx`. Nothing counts up on first render.
 */
import { Progress as ProgressPrimitive } from "@base-ui/react/progress";
import { useState } from "react";

import { cn } from "../../../../lib/utils";
import { Progress, ProgressLabel, ProgressTrack, ProgressValue } from "../../../progress";
import { formatSharePercent, inkAt, isFiniteNumber, toneColorVar } from "../../chart/chart-format";
import { ringArcPath } from "../../chart/chart-geometry";
import { blockTone } from "../block-utils";
import type { BlockTone, ProgressNode, ProgressSegment } from "../types";

type MeterState = "ok" | "warn" | "limit";

const PROGRESS_TONE = {
  neutral: "neutral",
  info: "info",
  success: "success",
  warning: "warning",
  danger: "destructive",
} as const;

function clampUnit(value: number): number {
  return Math.max(0, Math.min(1, value));
}

function meterState(ratio: number, warnAt: number | undefined): MeterState {
  if (!isFiniteNumber(warnAt)) return "ok";
  if (ratio >= 1) return "limit";
  return ratio >= clampUnit(warnAt) ? "warn" : "ok";
}

function stateTone(state: MeterState, tone: BlockTone): BlockTone {
  if (state === "limit") return "danger";
  if (state === "warn") return "warning";
  return tone;
}

function percentText(ratio: number): string {
  return `${Math.round(ratio * 100)}%`;
}

function SegmentedMeter({
  segments,
  label,
  warnAt,
}: {
  segments: readonly ProgressSegment[];
  label?: string;
  warnAt?: number;
}) {
  const locale = useLocale();
  const [active, setActive] = useState<string | null>(null);
  const parts = segments.map((segment, index) => ({
    key: `${index}:${segment.label}`,
    label: segment.label,
    value: isFiniteNumber(segment.value) ? Math.max(0, segment.value) : 0,
    color: toneColorVar(segment.tone) ?? inkAt(index),
  }));
  const sum = parts.reduce((total, part) => total + part.value, 0);
  const state = meterState(sum, warnAt);
  const scale = Math.max(1, sum);
  const threshold = isFiniteNumber(warnAt) ? clampUnit(warnAt) : null;

  return (
    <div
      className="flex min-w-0 flex-col gap-3 tabular-nums"
      data-slot="component-block-progress-segmented"
      data-state={state}
      onPointerLeave={() => setActive(null)}
    >
      <div className="flex flex-wrap items-baseline justify-between gap-2">
        <div className="min-w-0">
          {label ? <div className="text-meta font-medium text-fg">{label}</div> : null}
          <div className="mt-0.5 text-kpi-value leading-7 font-semibold text-fg-strong">
            {percentText(clampUnit(sum))}
          </div>
        </div>
        <span
          className={cn(
            "inline-flex items-center gap-1.5 rounded-xxs px-2 py-0.5 text-badge font-medium",
            state === "limit"
              ? "bg-destructive-tint text-destructive"
              : state === "warn"
                ? "bg-warning-tint text-warning"
                : "bg-surface-2/80 text-muted-foreground"
          )}
        >
          {state === "ok" ? null : (
            <span
              aria-hidden="true"
              className={cn(
                "size-1.5 rounded-full",
                state === "limit" ? "bg-destructive" : "bg-warning"
              )}
            />
          )}
          <span>
            {state === "limit"
              ? m.ui_content_limit_reached({}, { locale })
              : m.ui_content_used({ percentText: percentText(clampUnit(sum)) }, { locale })}
          </span>
        </span>
      </div>

      <ProgressPrimitive.Root
        aria-label={label ?? m.ui_content_usage({}, { locale })}
        className="relative"
        data-slot="progress"
        getAriaValueText={() =>
          m.ui_content_used({ percentText: percentText(clampUnit(sum)) }, { locale })
        }
        value={Math.round(clampUnit(sum) * 100)}
      >
        <ProgressTrack className="h-2 gap-0.5 overflow-hidden">
          {parts.map(part => {
            const width = (part.value / scale) * 100;
            if (width <= 0.1) return null;
            return (
              <span
                className={cn(
                  "h-full min-w-[3px] transition-opacity duration-150 first:rounded-l-full last:rounded-r-full",
                  active !== null && active !== part.key && "opacity-30"
                )}
                key={part.key}
                onPointerEnter={() => setActive(part.key)}
                style={{ width: `${width}%`, background: part.color }}
              />
            );
          })}
        </ProgressTrack>
        {threshold !== null && threshold > 0 && threshold < 1 ? (
          <span
            aria-hidden="true"
            className="pointer-events-none absolute -top-0.5 -bottom-0.5 w-px bg-warning/75"
            style={{ left: `${threshold * 100}%` }}
          />
        ) : null}
      </ProgressPrimitive.Root>

      <div className="flex flex-wrap items-center gap-x-4 gap-y-1.5">
        {parts.map(part => (
          <button
            className={cn(
              "inline-flex cursor-default items-center gap-1.5 bg-transparent p-0 text-meta transition-opacity duration-150 focus-visible:shadow-focus-ring focus-visible:outline-none",
              active !== null && active !== part.key && "opacity-40"
            )}
            key={part.key}
            onBlur={() => setActive(null)}
            onFocus={() => setActive(part.key)}
            onPointerEnter={() => setActive(part.key)}
            type="button"
          >
            <span
              aria-hidden="true"
              className="size-2 shrink-0 rounded-[2px]"
              style={{ background: part.color }}
            />
            <span className="text-muted-foreground">{part.label}</span>
            <span className="font-medium text-fg">{formatSharePercent(part.value * 100)}</span>
          </button>
        ))}
      </div>
    </div>
  );
}

function IndeterminateMeter({ label }: { label?: string }) {
  const locale = useLocale();
  return (
    <ProgressPrimitive.Root
      aria-label={label ?? m.ui_content_in_progress_2({}, { locale })}
      className="flex flex-col gap-1.5"
      data-slot="component-block-progress-indeterminate"
      value={null}
    >
      <div className="flex items-baseline justify-between gap-2">
        <span className="min-w-0 truncate text-meta font-medium text-fg">
          {label ?? m.ui_content_working({}, { locale })}
        </span>
        <span className="shrink-0 text-meta text-subtle tabular-nums">
          {m.ui_content_in_progress_2({}, { locale })}
        </span>
      </div>
      <ProgressTrack className="progress-glint relative h-1.5 overflow-hidden" />
    </ProgressPrimitive.Root>
  );
}

function RingMeter({
  ratio,
  label,
  tone,
  limit,
}: {
  ratio: number;
  label?: string;
  tone: BlockTone;
  limit: boolean;
}) {
  const locale = useLocale();
  const stroke = toneColorVar(tone) ?? "var(--color-fg)";
  const size = 48;
  const radius = 19;
  const percent = Math.round(ratio * 100);
  return (
    <ProgressPrimitive.Root
      aria-label={label ?? m.ui_content_progress({}, { locale })}
      className="flex items-center gap-3.5 tabular-nums"
      data-slot="component-block-progress-ring"
      data-tone={tone}
      value={percent}
    >
      <div className="relative flex size-12 shrink-0 items-center justify-center">
        <svg aria-hidden="true" className="size-full" fill="none" viewBox={`0 0 ${size} ${size}`}>
          <circle
            cx={size / 2}
            cy={size / 2}
            r={radius}
            stroke="var(--color-viz-grid)"
            strokeWidth="4"
          />
          {ratio >= 0.999 ? (
            <circle cx={size / 2} cy={size / 2} r={radius} stroke={stroke} strokeWidth="4" />
          ) : ratio > 0 ? (
            <path
              d={ringArcPath(0, ratio, radius, size / 2)}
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
        {limit ? (
          <div className="truncate text-meta leading-4 text-destructive">
            {m.ui_content_limit_reached({}, { locale })}
          </div>
        ) : null}
      </div>
    </ProgressPrimitive.Root>
  );
}

export function ProgressNodeView({
  value,
  label,
  tone,
  segments,
  variant = "bar",
  warnAt,
}: ProgressNode["props"]) {
  const locale = useLocale();
  if (segments && segments.length > 0) {
    return <SegmentedMeter label={label} segments={segments} warnAt={warnAt} />;
  }
  if (value === null || !isFiniteNumber(value)) {
    return <IndeterminateMeter label={label} />;
  }

  const ratio = clampUnit(value);
  const state = meterState(ratio, warnAt);
  const effective = stateTone(state, blockTone(tone));
  const percent = Math.round(ratio * 100);

  if (variant === "ring") {
    return <RingMeter label={label} limit={state === "limit"} ratio={ratio} tone={effective} />;
  }

  return (
    <Progress
      aria-label={label ? undefined : m.ui_content_progress({}, { locale })}
      className={cn(
        "gap-y-1.5 [&_[data-slot=progress-indicator]]:rounded-full",
        effective === "neutral" && "[&_[data-slot=progress-indicator]]:bg-fg/75"
      )}
      data-state={state}
      tone={PROGRESS_TONE[effective]}
      value={percent}
    >
      {label ? (
        <ProgressLabel className="min-w-0 truncate text-meta font-medium text-fg">
          {label}
        </ProgressLabel>
      ) : null}
      <ProgressValue
        className={cn(
          "text-meta tabular-nums",
          state === "limit" ? "text-destructive" : "text-muted-foreground"
        )}
      >
        {() =>
          state === "limit" ? m.ui_content_limit_reached_2({ percent }, { locale }) : `${percent}%`
        }
      </ProgressValue>
    </Progress>
  );
}
