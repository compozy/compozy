import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/ui_content";
import { useLocale } from "@compozy/i18n/react";
/**
 * `stat` and the horizontal stat strip. A numeric `value` with a numeric `previous` shows the
 * absolute change in the value's own format ("−6"); `goodWhen` picks the success or danger
 * tone. Without `previous`, the `delta` string shows in the `tone` ink. `size: "hero"` is the
 * unboxed focal figure. Values swap without motion.
 */
import type { ReactNode } from "react";

import { cn } from "../../../../lib/utils";
import { Chart } from "../../chart/chart";
import { isFiniteNumber, signedDelta } from "../../chart/chart-format";
import { Metric, type MetricTone } from "../../metric";
import { BlockIcon } from "../block-icon";
import { blockTone, formatBlockValue } from "../block-utils";
import type { BlockTone, StatNode } from "../types";

type DeltaTone = "success" | "danger" | "neutral" | "warning" | "info";

interface StatDelta {
  text: string;
  tone: DeltaTone;
  direction: "up" | "down" | "flat";
}

const METRIC_TONE: Record<BlockTone, MetricTone> = {
  neutral: "default",
  info: "default",
  success: "success",
  warning: "warning",
  danger: "destructive",
};

const DELTA_TONE_CLASS: Record<DeltaTone, string> = {
  success: "bg-success-tint text-success",
  danger: "bg-destructive-tint text-destructive",
  warning: "bg-warning-tint text-warning",
  info: "bg-info-tint text-info",
  neutral: "bg-neutral-tint text-muted-foreground",
};

function stringDirection(text: string): StatDelta["direction"] {
  const head = text.trim();
  if (head.startsWith("+")) return "up";
  if (head.startsWith("-") || head.startsWith("−")) return "down";
  return "flat";
}

function resolveDelta(props: StatNode["props"], locale: Locale): StatDelta | null {
  const { value, previous, format, goodWhen, delta, tone } = props;
  if (isFiniteNumber(value) && isFiniteNumber(previous)) {
    const computed = signedDelta(value, previous, format ?? "number", goodWhen ?? "up", locale);
    if (!computed) return null;
    const deltaTone: DeltaTone =
      computed.good === null ? "neutral" : computed.good ? "success" : "danger";
    return { text: computed.text, tone: deltaTone, direction: computed.direction };
  }
  if (delta && delta.trim()) {
    return { text: delta.trim(), tone: blockTone(tone), direction: stringDirection(delta) };
  }
  return null;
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

function StatDeltaPill({ delta }: { delta: StatDelta }) {
  return (
    <span
      className={cn(
        "inline-flex h-pill-xs items-center gap-1 rounded-xxs px-1.5 text-badge font-medium tabular-nums",
        DELTA_TONE_CLASS[delta.tone]
      )}
      data-slot="stat-delta"
      data-tone={delta.tone}
    >
      {delta.direction === "flat" ? null : <DeltaTriangle direction={delta.direction} />}
      <span>{delta.text}</span>
    </span>
  );
}

function StatSpark({
  label,
  spark,
  format,
  hero,
}: {
  label: string;
  spark?: number[];
  format?: string;
  hero: boolean;
}) {
  const locale = useLocale();
  if (!spark || spark.length < 2) return null;
  return (
    <Chart
      ariaLabel={m.ui_content_trend({ label }, { locale })}
      axis={false}
      format={format}
      height={hero ? 44 : 30}
      kind="sparkline"
      labels={spark.map((_, index) => `#${index + 1}`)}
      series={[{ label, values: spark }]}
    />
  );
}

interface StatViewProps {
  label: string;
  display: string;
  deltaNode: ReactNode;
  format?: string;
  spark?: number[];
  icon?: string;
  caption?: string;
}

function hasSpark(spark: number[] | undefined): spark is number[] {
  return spark !== undefined && spark.length > 1;
}

function StatHeroView({ label, display, deltaNode, format, spark, icon, caption }: StatViewProps) {
  return (
    <div
      className="flex min-w-0 flex-col gap-2 @[400px]/card:flex-row @[400px]/card:items-end @[400px]/card:justify-between"
      data-slot="component-block-stat-hero"
    >
      <div className="min-w-0 flex-1">
        <div className="flex items-center gap-1.5 text-meta font-normal text-muted-foreground">
          {icon ? <BlockIcon className="size-4 text-subtle" token={icon} /> : null}
          <span className="truncate">{label}</span>
        </div>
        <div className="mt-1 flex flex-wrap items-baseline gap-2.5">
          <span className="text-[calc(2rem*var(--user-text-scale))] leading-[1.125] font-medium tracking-tight text-fg-strong tabular-nums">
            {display}
          </span>
          {deltaNode}
        </div>
        {caption ? (
          <p className="m-0 mt-1 text-small-body leading-5 text-muted-foreground [overflow-wrap:anywhere]">
            {caption}
          </p>
        ) : null}
      </div>
      {hasSpark(spark) ? (
        <div className="w-full shrink-0 @[400px]/card:w-36">
          <StatSpark format={format} hero label={label} spark={spark} />
        </div>
      ) : null}
    </div>
  );
}

function StatLabel({ label, icon }: { label: string; icon?: string }) {
  if (!icon) return label;
  return (
    <span className="inline-flex min-w-0 items-center gap-1.5">
      <BlockIcon className="size-3.5 text-subtle" token={icon} />
      <span className="truncate">{label}</span>
    </span>
  );
}

function StatCardView({
  label,
  display,
  deltaNode,
  format,
  spark,
  icon,
  caption,
  grouped,
  metricTone,
}: StatViewProps & { grouped: boolean; metricTone: MetricTone }) {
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
        label={<StatLabel icon={icon} label={label} />}
        labelCase="sentence"
        size="default"
        subtext={deltaNode}
        tone={metricTone}
        value={display}
      />
      {caption ? (
        <p className="m-0 text-transcript-caption leading-4 text-subtle">{caption}</p>
      ) : null}
      {hasSpark(spark) ? (
        <div className="pt-0.5">
          <StatSpark format={format} hero={false} label={label} spark={spark} />
        </div>
      ) : null}
    </div>
  );
}

export function StatNodeView(props: StatNode["props"] & { grouped?: boolean }) {
  const locale = useLocale();
  const { label, value, format, spark, size = "md", icon, caption, tone, grouped = false } = props;
  const delta = resolveDelta(props, locale);
  const view: StatViewProps = {
    label,
    display: formatBlockValue(value, format, locale),
    deltaNode: delta ? <StatDeltaPill delta={delta} /> : undefined,
    format,
    spark,
    icon,
    caption,
  };
  if (size === "hero") return <StatHeroView {...view} />;
  const metricTone: MetricTone = !delta && tone ? METRIC_TONE[blockTone(tone)] : "default";
  return <StatCardView {...view} grouped={grouped} metricTone={metricTone} />;
}

function stripColumnsClass(count: number): string {
  if (count <= 1) return "grid-cols-1";
  if (count === 2) {
    return "grid-cols-1 divide-y divide-line-soft @[360px]/card:grid-cols-2 @[360px]/card:divide-x @[360px]/card:divide-y-0";
  }
  if (count === 3) {
    return "grid-cols-1 divide-y divide-line-soft @[400px]/card:grid-cols-3 @[400px]/card:divide-x @[400px]/card:divide-y-0";
  }
  return "grid-cols-1 divide-y divide-line-soft @[400px]/card:grid-cols-[repeat(auto-fit,minmax(144px,1fr))] @[400px]/card:divide-x @[400px]/card:divide-y-0";
}

/** A horizontal stack of only `stat` nodes renders as one hairline strip. */
export function StatStripView({
  stats,
  columns,
}: {
  stats: readonly StatNode[];
  columns?: 2 | 3 | 4;
}) {
  return (
    <div
      className={cn(
        "grid overflow-hidden rounded-md bg-surface-2/45 shadow-hairline-inset",
        stripColumnsClass(Math.max(stats.length, columns ?? 0))
      )}
      data-slot="component-block-stat-strip"
    >
      {stats.map(node => (
        <StatNodeView
          grouped
          key={node.id ?? `${node.props.label}:${String(node.props.value)}`}
          {...node.props}
        />
      ))}
    </div>
  );
}
