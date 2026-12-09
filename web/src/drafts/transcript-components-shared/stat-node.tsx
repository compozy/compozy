/**
 * `stat` node and horizontal stat-strip renderer for `ComponentBlockView` (map v2 §2 & §4).
 *
 * Supports:
 * - Raw numeric `value` + `format` / `unit`, auto-computed delta from `previous` + `goodWhen`,
 *   or explicit `delta` string (backwards compatible with rounds 1–4).
 * - `size="hero"` (unboxed focal point: 32 px weight-500 figure, optional 20 px icon, delta pill,
 *   muted caption, and optional inline sparkline — matching `aui-weather` / `aui-chart`).
 * - `size="md"` (20 px weight-500 `tabular-nums`, optional 14 px icon + sparkline).
 * - Live motion: numeric values roll smoothly over 720 ms ONLY on subsequent updates, never on mount.
 */
import { useEffect, useRef, useState, type ReactNode } from "react";

import { Metric, cn, type MetricTone } from "@compozy/ui";

import { TranscriptTokenIcon } from "./extension-mark";
import type { GoodWhen, NumericFormat, StatNode, TranscriptTone } from "./types";
import {
  computeDeltaFromPrevious,
  formatMetricValue,
  isFiniteNumber,
  prefersReducedMotion,
  safeFormat,
} from "./viz/format";
import { TrendChart } from "./viz/trend-chart";

const METRIC_TONE: Record<TranscriptTone, MetricTone> = {
  neutral: "default",
  info: "default",
  success: "success",
  warning: "warning",
  danger: "destructive",
};

const ROLL_DURATION_MS = 720;

interface ParsedDelta {
  direction: "up" | "down" | "flat";
  pillText: string;
  contextText: string | null;
  good?: boolean | null;
}

function parseDelta(raw: string, goodWhen?: GoodWhen): ParsedDelta {
  const trimmed = raw.trim();
  const [head, ...rest] = trimmed.split(/\s+/u);
  const pillSource = head ?? trimmed;
  const contextText = rest.length > 0 ? rest.join(" ") : null;

  if (/^[±]?0+(?:\.0+)?%?$/u.test(pillSource) || pillSource.toLowerCase() === "flat") {
    return { direction: "flat", pillText: pillSource, contextText, good: null };
  }
  if (pillSource.startsWith("+")) {
    return {
      direction: "up",
      pillText: pillSource.slice(1),
      contextText,
      good: goodWhen ? goodWhen === "up" : undefined,
    };
  }
  if (pillSource.startsWith("-") || pillSource.startsWith("−")) {
    return {
      direction: "down",
      pillText: pillSource.slice(1),
      contextText,
      good: goodWhen ? goodWhen === "down" : undefined,
    };
  }
  return { direction: "flat", pillText: pillSource, contextText, good: null };
}

function DeltaTriangle({ direction }: { direction: "up" | "down" }) {
  return (
    <svg
      aria-hidden="true"
      className="size-2 shrink-0"
      style={direction === "down" ? { transform: "scaleY(-1)" } : undefined}
      viewBox="0 0 8 8"
    >
      <path d="M4 1.2 7.2 6.4H.8L4 1.2Z" fill="currentColor" />
    </svg>
  );
}

function deltaToneClass(
  direction: "up" | "down" | "flat",
  tone?: TranscriptTone,
  good?: boolean | null
): string {
  if (direction === "flat") return "bg-neutral-tint text-muted-foreground";
  if (tone === "success") return "bg-success-tint text-success";
  if (tone === "danger") return "bg-destructive-tint text-destructive";
  if (tone === "warning") return "bg-warning-tint text-warning";
  if (tone === "info") return "bg-info-tint text-info";
  if (tone === "neutral") return "bg-neutral-tint text-muted-foreground";
  if (good === true) return "bg-success-tint text-success";
  if (good === false) return "bg-destructive-tint text-destructive";
  return direction === "up"
    ? "bg-success-tint text-success"
    : "bg-destructive-tint text-destructive";
}

function formatStatValue(value: string | number, format?: NumericFormat, unit?: string): string {
  if (typeof value === "number") {
    if (!isFiniteNumber(value)) return "—";
    return safeFormat(n => formatMetricValue(n, format ?? "number", { unit }), value);
  }
  const trimmed = value.trim();
  if (trimmed === "" || trimmed === "NaN" || trimmed === "Infinity" || trimmed === "-Infinity") {
    return "—";
  }
  return unit ? `${trimmed}\u00a0${unit}` : trimmed;
}

const NUMBER_TOKEN_RE = /\d[\d,]*(?:\.\d+)?/gu;

function interpolateStatString(from: string, to: string, t: number): string | null {
  const fromMatches = [...from.matchAll(NUMBER_TOKEN_RE)];
  const toMatches = [...to.matchAll(NUMBER_TOKEN_RE)];
  if (fromMatches.length === 0 || fromMatches.length !== toMatches.length) return null;

  const fromSkeleton = from.replace(NUMBER_TOKEN_RE, "#");
  const toSkeleton = to.replace(NUMBER_TOKEN_RE, "#");
  if (fromSkeleton !== toSkeleton) return null;

  let index = 0;
  return to.replace(NUMBER_TOKEN_RE, match => {
    const startRaw = fromMatches[index]![0];
    index += 1;
    const startNum = Number(startRaw.replace(/,/gu, ""));
    const endNum = Number(match.replace(/,/gu, ""));
    if (!Number.isFinite(startNum) || !Number.isFinite(endNum)) return match;
    const current = startNum + (endNum - startNum) * t;
    const decimalPart = match.split(".")[1];
    const hasComma = match.includes(",");
    if (decimalPart) {
      const fixed = current.toFixed(decimalPart.length);
      return hasComma ? Number(fixed).toLocaleString("en-US") : fixed;
    }
    const rounded = Math.round(current);
    return hasComma ? rounded.toLocaleString("en-US") : String(rounded);
  });
}

function useRollingStatText(formatted: string): { display: string; swapKey: number } {
  const prevRef = useRef(formatted);
  const [display, setDisplay] = useState(formatted);
  const [swapKey, setSwapKey] = useState(0);

  useEffect(() => {
    const previous = prevRef.current;
    if (previous === formatted) return;
    prevRef.current = formatted;

    if (prefersReducedMotion()) {
      setDisplay(formatted);
      return;
    }

    if (interpolateStatString(previous, formatted, 0.5) === null) {
      setDisplay(formatted);
      setSwapKey(k => k + 1);
      return;
    }

    const startTime = performance.now();
    let frameId = 0;
    const step = (now: number) => {
      const progress = Math.min(1, (now - startTime) / ROLL_DURATION_MS);
      const eased = 1 - (1 - progress) ** 3;
      const next = interpolateStatString(previous, formatted, eased);
      setDisplay(next ?? formatted);
      if (progress < 1) {
        frameId = window.requestAnimationFrame(step);
      }
    };
    frameId = window.requestAnimationFrame(step);
    return () => window.cancelAnimationFrame(frameId);
  }, [formatted]);

  return { display, swapKey };
}

function resolveDelta(props: StatNode["props"]): ParsedDelta | null {
  if (props.delta) {
    return parseDelta(props.delta, props.goodWhen);
  }
  if (isFiniteNumber(props.value) && isFiniteNumber(props.previous)) {
    const computed = computeDeltaFromPrevious(
      props.value,
      props.previous,
      props.format ?? "number",
      props.goodWhen ?? "up"
    );
    if (!computed) return null;
    return {
      direction: computed.direction,
      pillText: computed.text,
      contextText: props.deltaLabel ?? null,
      good: computed.good,
    };
  }
  return null;
}

function StatDelta({ parsed, tone }: { parsed: ParsedDelta; tone?: TranscriptTone }) {
  return (
    <span className="inline-flex max-w-full flex-wrap items-center gap-1.5">
      <span
        className={cn(
          "inline-flex h-pill-xs items-center gap-1 rounded-xxs px-1.5 text-badge font-medium tabular-nums",
          deltaToneClass(parsed.direction, tone, parsed.good)
        )}
      >
        {parsed.direction !== "flat" ? <DeltaTriangle direction={parsed.direction} /> : null}
        <span>{parsed.pillText}</span>
      </span>
      {parsed.contextText ? (
        <span className="truncate text-transcript-caption text-subtle">{parsed.contextText}</span>
      ) : null}
    </span>
  );
}

type StatViewProps = StatNode["props"] & { grouped?: boolean };

function StatSpark({
  spark,
  sparkLabels,
  label,
  format,
  unit,
  size,
}: Pick<StatViewProps, "sparkLabels" | "label" | "format" | "unit" | "size"> & {
  spark: readonly number[];
}) {
  return (
    <TrendChart
      axis={false}
      format={format}
      height={size === "hero" ? 44 : 30}
      label={label}
      labels={sparkLabels ?? spark.map((_, i) => `#${i + 1}`)}
      series={[{ label, values: spark }]}
      unit={unit}
      variant="sparkline"
    />
  );
}

function sparkValues(spark?: readonly number[]): readonly number[] | null {
  return spark && spark.length > 1 ? spark : null;
}

interface StatBodyProps {
  props: StatViewProps;
  display: string;
  swapKey: number;
  delta: ReactNode;
}

/** Hero stat: one unboxed focal point (`aui-weather`, balances, MRR, open task count). */
function HeroStat({ props, display, swapKey, delta }: StatBodyProps) {
  const { label, icon, caption } = props;
  const spark = sparkValues(props.spark);
  return (
    <div
      className="flex min-w-0 flex-col gap-2 @[400px]/card:flex-row @[400px]/card:items-end @[400px]/card:justify-between"
      data-slot="component-block-stat-hero"
    >
      <div className="min-w-0 flex-1">
        <div className="flex items-center gap-1.5 text-meta font-normal text-muted-foreground">
          {icon ? <TranscriptTokenIcon className="size-4 text-subtle" token={icon} /> : null}
          <span className="truncate">{label}</span>
        </div>
        <div className="mt-1 flex flex-wrap items-baseline gap-2.5">
          <span
            className={cn(
              "text-[32px] leading-9 font-medium tracking-tight text-fg-strong tabular-nums",
              swapKey > 0 && "tcb-live-swap"
            )}
            key={swapKey}
          >
            {display}
          </span>
          {delta}
        </div>
        {caption ? (
          <p className="m-0 mt-1 text-small-body leading-5 text-muted-foreground [overflow-wrap:anywhere]">
            {caption}
          </p>
        ) : null}
      </div>
      {spark ? (
        <div className="w-full shrink-0 @[400px]/card:w-36">
          <StatSpark {...props} spark={spark} />
        </div>
      ) : null}
    </div>
  );
}

function StatLabel({ label, icon }: { label: string; icon: NonNullable<StatViewProps["icon"]> }) {
  return (
    <span className="inline-flex min-w-0 items-center gap-1.5">
      <TranscriptTokenIcon className="size-3.5 shrink-0 text-subtle" token={icon} />
      <span className="truncate">{label}</span>
    </span>
  );
}

function TileStat({
  props,
  display,
  swapKey,
  delta,
  metricTone,
}: StatBodyProps & { metricTone: MetricTone }) {
  const { label, icon, caption, grouped = false } = props;
  const spark = sparkValues(props.spark);
  return (
    <div
      className={cn(
        "flex min-w-0 flex-col justify-between gap-2",
        grouped
          ? "rounded-none bg-transparent px-3.5 py-3"
          : "rounded-md bg-surface-2/45 px-3.5 py-3 shadow-hairline-inset"
      )}
      data-slot="component-block-stat"
    >
      <Metric
        className="gap-1 bg-transparent p-0 [box-shadow:none] [&_[data-slot=metric-label]]:text-eyebrow [&_[data-slot=metric-label]]:font-normal [&_[data-slot=metric-label]]:text-subtle [&_[data-slot=metric-subtext]]:flex [&_[data-slot=metric-subtext]]:items-center [&_[data-slot=metric-subtext]]:overflow-visible [&_[data-slot=metric-value]]:font-medium"
        label={icon ? <StatLabel icon={icon} label={label} /> : label}
        labelCase="sentence"
        size="default"
        subtext={delta}
        tone={metricTone}
        value={
          <span className={swapKey > 0 ? "tcb-live-swap" : undefined} key={swapKey}>
            {display}
          </span>
        }
      />
      {caption ? (
        <p className="m-0 text-transcript-caption leading-4 text-subtle">{caption}</p>
      ) : null}
      {spark ? (
        <div className="pt-0.5">
          <StatSpark {...props} spark={spark} />
        </div>
      ) : null}
    </div>
  );
}

export function StatNodeView(props: StatViewProps) {
  const formatted = formatStatValue(props.value, props.format, props.unit);
  const { display, swapKey } = useRollingStatText(formatted);
  const parsed = resolveDelta(props);
  const delta = parsed ? <StatDelta parsed={parsed} tone={props.tone} /> : undefined;
  const body: StatBodyProps = { props, display, swapKey, delta };

  if (props.size === "hero") return <HeroStat {...body} />;
  const metricTone: MetricTone =
    !parsed && props.tone ? (METRIC_TONE[props.tone] ?? "default") : "default";
  return <TileStat {...body} metricTone={metricTone} />;
}

function statGridColsClass(count: number): string {
  if (count <= 1) return "grid-cols-1";
  if (count === 2) {
    return "grid-cols-1 divide-y divide-line-soft @[360px]/card:grid-cols-2 @[360px]/card:divide-x @[360px]/card:divide-y-0";
  }
  if (count === 3) {
    return "grid-cols-1 divide-y divide-line-soft @[400px]/card:grid-cols-3 @[400px]/card:divide-x @[400px]/card:divide-y-0";
  }
  return "grid-cols-1 divide-y divide-line-soft @[400px]/card:grid-cols-[repeat(auto-fit,minmax(144px,1fr))] @[400px]/card:divide-x @[400px]/card:divide-y-0";
}

export function StatStripView({
  stats,
  columns,
}: {
  stats: readonly StatNode[];
  columns?: number;
}) {
  const trackCount = Math.max(stats.length, columns ?? 0);
  return (
    <div
      className={cn(
        "grid overflow-hidden rounded-md bg-surface-2/45 shadow-hairline-inset",
        statGridColsClass(trackCount)
      )}
      data-slot="component-block-stat-strip"
    >
      {stats.map(node => (
        <StatNodeView grouped key={node.id ?? node.props.label} {...node.props} />
      ))}
    </div>
  );
}
