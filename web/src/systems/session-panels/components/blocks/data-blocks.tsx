import * as m from "@compozy/i18n/messages/panels";
import { useLocale } from "@compozy/i18n/react";
import { cn, Empty, StackedProgress, type StackedProgressSegment } from "@compozy/ui";
import { Inbox } from "@compozy/ui/icons";
import { use } from "react";

import { panelMetricValue, panelSignalTone, panelToneTextClass } from "../../lib/panel-format";
import type { PanelBlock, PanelMetric, PanelSegment } from "../../types";
import { assignmentCounts } from "../overview/assignment-counts";
import { WorkProgressContext } from "../overview/work-views";
import { PanelActionButton } from "./panel-action-button";

function rowsOf<T>(items: readonly T[], size: number): T[][] {
  const rows: T[][] = [];
  for (let index = 0; index < items.length; index += size)
    rows.push(items.slice(index, index + size));
  return rows;
}

/** `metric_grid`: two flat columns with one hairline between rows and no box per metric. */
export function MetricGridBlock({ block }: { block: PanelBlock }) {
  const locale = useLocale();
  const metrics: readonly PanelMetric[] = block.metrics ?? [];
  return (
    <dl className="@container/metrics m-0 flex flex-col" data-slot="panel-metric-grid-block">
      {rowsOf(metrics, 2).map((row, index) => (
        <div
          className={cn(
            "grid grid-cols-2 gap-x-6 gap-y-2.5 py-2.5 first:pt-0 @max-[15rem]/metrics:grid-cols-1",
            index > 0 && "border-t border-line-soft"
          )}
          key={row.map(metric => metric.label).join("|")}
        >
          {row.map(metric => (
            <div className="flex min-w-0 flex-col gap-0.5 wrap-anywhere" key={metric.label}>
              <dt className="text-micro text-muted-foreground">{metric.label}</dt>
              <dd className="m-0 text-heading font-semibold text-fg-strong tabular-nums">
                {panelMetricValue(metric.value, locale)}
              </dd>
              {metric.hint ? (
                <p className="m-0 text-micro leading-snug text-subtle">{metric.hint}</p>
              ) : null}
            </div>
          ))}
        </div>
      ))}
    </dl>
  );
}

function stackedTone(tone: string): "neutral" | "attn" | "destructive" {
  const signal = panelSignalTone(tone);
  if (signal === "attention") return "attn";
  if (signal === "danger") return "destructive";
  return "neutral";
}

function WorkProgress({
  label,
  total,
  segments,
  failed,
}: {
  label: string;
  total: number;
  segments: readonly PanelSegment[];
  /** Usage has no failure count. A group with no failures reports zero. */
  failed?: number;
}) {
  const locale = useLocale();

  const assignment = failed !== undefined;
  return (
    <div
      className={cn("flex min-w-0 items-center gap-3", assignment ? "w-full" : "grow basis-56")}
      data-slot="panel-progress-block"
    >
      {!assignment ? (
        <span className="text-meta text-muted-foreground tabular-nums [overflow-wrap:anywhere]">
          {label}
        </span>
      ) : null}
      <div
        className={cn(
          "flex flex-1 items-center gap-3",
          assignment ? "min-w-0" : "min-w-14 max-w-40"
        )}
      >
        <StackedProgress
          ariaLabel={[label, ...segments.map(segment => segment.label + " " + segment.value)].join(
            ", "
          )}
          className="h-1 min-w-0 flex-1"
          segments={segments.map((segment): StackedProgressSegment => ({
            label: segment.label,
            value: segment.value,
            tone: !assignment
              ? "neutral"
              : segment.tone === "destructive"
                ? "destructive"
                : "success",
          }))}
          total={total}
        />
        {assignment && failed > 0 ? (
          <span className="text-meta text-destructive tabular-nums">
            {failed.toLocaleString(locale)} {m.panels_failed({}, { locale })}
          </span>
        ) : null}
      </div>
    </div>
  );
}

/** Work groups already carry the completion label. A failed assignment must not count as finished. */
export function ProgressBlock({ block }: { block: PanelBlock }) {
  const locale = useLocale();
  const segments = block.segments ?? [];
  const sum = segments.reduce((total, segment) => total + Math.max(0, segment.value), 0);
  const total = Math.max(block.total ?? 0, sum);
  const label = block.label ?? "";
  const placement = use(WorkProgressContext);
  const counts = placement === "assignment" ? assignmentCounts(block) : null;
  if (
    counts ||
    (placement === "usage" && segments.length === 1 && segments[0]?.tone === "neutral")
  ) {
    return <WorkProgress label={label} total={total} segments={segments} failed={counts?.failed} />;
  }
  return (
    <div className="flex min-w-0 flex-col gap-2" data-slot="panel-progress-block">
      <div className="flex min-w-0 flex-wrap items-baseline justify-between gap-x-2 gap-y-0.5">
        <span className="wrap-anywhere text-small-body font-medium text-fg-strong">{label}</span>
        <span className="shrink-0 text-micro text-subtle tabular-nums">
          {sum.toLocaleString(locale)} / {total.toLocaleString(locale)}
        </span>
      </div>
      <StackedProgress
        ariaLabel={`${label}: ${segments.map(segment => `${segment.label} ${segment.value}`).join(", ")}`}
        segments={segments.map(segment => ({
          value: Math.max(0, segment.value),
          tone: stackedTone(segment.tone),
          label: segment.label,
        }))}
        total={total}
      />
      <ul className="m-0 flex list-none flex-wrap items-center gap-x-4 gap-y-1 p-0">
        {segments.map(segment => (
          <li className="flex items-center gap-1.5 text-micro" key={segment.label}>
            <span className={cn("font-medium tabular-nums", panelToneTextClass(segment.tone))}>
              {segment.value.toLocaleString(locale)}
            </span>
            <span className="text-muted-foreground">{segment.label}</span>
            {total > 0 ? (
              <span className="text-subtle tabular-nums">
                {Math.round((segment.value / total) * 100)}%
              </span>
            ) : null}
          </li>
        ))}
      </ul>
    </div>
  );
}

/** `empty`: a compact framed empty state with an optional hint and action. */
export function EmptyBlock({ block }: { block: PanelBlock }) {
  const bound = block.action ?? null;
  return (
    <div data-slot="panel-empty-block">
      <Empty
        action={bound ? <PanelActionButton action={bound} /> : undefined}
        className="min-h-0 flex-row flex-wrap items-center justify-start gap-2.5 px-3 py-2 text-left [&_[data-slot=empty-action]]:mt-0 [&_[data-slot=empty-action]]:shrink-0 [&_[data-slot=empty-title]]:min-w-0 [&_[data-slot=empty-title]]:flex-1"
        framed
        icon={Inbox}
        size="compact"
        title={
          <span className="flex min-w-0 flex-col gap-0.5">
            <span className="wrap-anywhere text-meta font-medium text-fg">{block.text}</span>
            {block.hint ? (
              <span className="text-micro font-normal leading-snug text-muted-foreground">
                {block.hint}
              </span>
            ) : null}
          </span>
        }
      />
    </div>
  );
}
