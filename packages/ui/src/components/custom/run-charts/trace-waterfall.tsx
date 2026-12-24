"use client";

/**
 * Every turn and tool call on one clock: a tree at the left and a bar for each line at the right.
 * Ported from the AffectUI component "trace-waterfall", clean style. AffectUI owns the original and its licence.
 */
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/ui_trace_charts";
import { useLocale } from "@compozy/i18n/react";
import type { ComponentProps, CSSProperties, ReactNode } from "react";

import { Sparkles } from "../../../icons";
import { cn } from "../../../lib/utils";
import { Pill } from "../pill";
import { PillGroup } from "../pill-group";
import { useTraceWaterfall } from "./hooks/use-trace-waterfall";
import { formatChartTick } from "./shared/format";
import { axisPercent, clockLabels, type TraceAxis } from "./trace-axis-model";
import { lineTag } from "./trace-line-tag";
import {
  callCoverage,
  reachesNow,
  rowsState,
  type TraceCounts,
  type TraceRoot,
} from "./trace-model";
import { TRACE_STATE_TEXT, TRACE_STATE_TONE } from "./trace-texts";
import type { TraceFilter, TraceRow, TraceTarget, TraceTurnState } from "./trace-types";
import { TraceWaterfallDetails } from "./trace-waterfall-details";
import { TraceWaterfallLine } from "./trace-waterfall-line";

export interface TraceWaterfallProps extends Omit<ComponentProps<"section">, "title" | "children"> {
  title: string;
  /** Participants with their turns, in display order. */
  rows: readonly TraceRow[];
  /** A line above all rows. Without it, each row is a top line. */
  root?: TraceRoot;
  /** Epoch milliseconds at the left edge. */
  start: number;
  /** Epoch milliseconds of the shown moment. Running bars end here. */
  now: number;
  /**
   * The shown moment follows the clock of the reader. Defaults to true while the rows run. Set it to
   * false for a held moment: its open bars stay, and nothing says that the trace is live.
   */
  live?: boolean;
  filter?: TraceFilter;
  defaultFilter?: TraceFilter;
  onFilterChange?: (filter: TraceFilter) => void;
  /** Buttons in the details of a line. */
  renderActions?: (target: TraceTarget) => ReactNode;
}

/** Only a complete read can tell that no call failed. */
const NO_ERRORS_TEXT = {
  complete: m.ui_trace_charts_no_errors,
  loading: m.ui_trace_charts_details_loading,
  partial: m.ui_trace_charts_no_errors_partial,
};

function filterItems(errors: number, locale: Locale) {
  return [
    { value: "all" as const, label: m.ui_trace_charts_filter_all({}, { locale }) },
    { value: "calls" as const, label: m.ui_trace_charts_stat_calls({}, { locale }) },
    {
      value: "errors" as const,
      label: m.ui_trace_charts_filter_errors({ count: errors }, { locale }),
    },
  ];
}

function WaterfallHead({
  title,
  subject,
  state,
  live,
  locale,
}: {
  title: string;
  subject?: string;
  state: TraceTurnState;
  live: boolean;
  locale: Locale;
}) {
  return (
    <header className="flex min-w-0 items-center gap-2 border-b border-line-soft py-3 pr-3.5 pl-4 @max-[560px]/trace:px-3 @max-[560px]/trace:py-2.5">
      <Sparkles aria-hidden="true" className="size-3.5 shrink-0 text-brand" />
      <h3 className="m-0 min-w-0 truncate text-small-body font-medium text-fg-strong">{title}</h3>
      <span className="min-w-0 flex-1 truncate text-small-body text-muted-foreground" dir="auto">
        {subject}
      </span>
      <Pill aria-live="polite" className="shrink-0" size="xs" tone={TRACE_STATE_TONE[state]}>
        {live ? <Pill.Dot pulse /> : null}
        {live ? m.ui_trace_charts_live({}, { locale }) : TRACE_STATE_TEXT[state]({}, { locale })}
      </Pill>
    </header>
  );
}

function WaterfallStats({ counts, locale }: { counts: TraceCounts; locale: Locale }) {
  const stats = [
    { id: "turns", label: m.ui_trace_charts_stat_turns({}, { locale }), value: counts.turns },
    { id: "calls", label: m.ui_trace_charts_stat_calls({}, { locale }), value: counts.calls },
    { id: "errors", label: m.ui_trace_charts_stat_errors({}, { locale }), value: counts.errors },
  ];
  return (
    <dl className="m-0 grid grid-cols-3 divide-x divide-line-soft border-b border-line-soft py-3">
      {stats.map(stat => (
        <div
          className="min-w-0 px-4 first:pl-5.5 @max-[560px]/trace:px-3 @max-[560px]/trace:first:pl-4"
          key={stat.id}
        >
          <dt className="truncate text-meta text-muted-foreground">{stat.label}</dt>
          <dd
            className={cn(
              "m-0 text-item-title font-medium text-fg-strong tabular-nums",
              stat.id === "errors" && stat.value > 0 && "text-destructive"
            )}
          >
            {stat.value.toLocaleString(locale)}
          </dd>
        </div>
      ))}
    </dl>
  );
}

function WaterfallGrid({
  axis,
  now,
  open,
  live,
  locale,
  width,
  layerRef,
}: {
  axis: TraceAxis;
  now: number;
  /** The open bars end at the shown moment, so it has a line. */
  open: boolean;
  live: boolean;
  locale: Locale;
  width: number;
  layerRef: (element: HTMLDivElement | null) => void;
}) {
  const at = axisPercent(axis, now);
  const labels = clockLabels(axis, open ? now : null, width);
  return (
    <div
      aria-hidden="true"
      className="pointer-events-none absolute inset-y-0 right-4 left-64 overflow-hidden @max-[560px]/trace:right-3 @max-[560px]/trace:left-2.5"
      ref={layerRef}
    >
      {axis.ticks.map(tick => (
        <span
          className="absolute inset-y-0 w-px animate-in bg-line-soft duration-slow fade-in-0 transition-[left] ease-out @max-[560px]/trace:bottom-auto @max-[560px]/trace:h-7.5"
          key={tick}
          style={{ left: `${axisPercent(axis, tick)}%` }}
        >
          {labels.ticks.has(tick) ? (
            <span className="absolute top-1.75 left-1.5 text-meta leading-4 whitespace-nowrap text-muted-foreground tabular-nums">
              {formatChartTick(tick, axis.step, locale)}
            </span>
          ) : null}
        </span>
      ))}
      {open ? (
        <span
          className="absolute inset-y-0 w-px bg-fg-strong/45 @max-[560px]/trace:bottom-auto @max-[560px]/trace:h-7.5"
          data-trace-now=""
          style={{ left: `${at}%` }}
        >
          {live ? (
            <span className="absolute top-7 -left-0.5 size-1.25 rounded-pill bg-brand ring-3 ring-card" />
          ) : null}
          {labels.now ? (
            <span className="absolute top-1.75 left-1 text-meta leading-4 whitespace-nowrap text-fg tabular-nums">
              {formatChartTick(now, axis.step, locale)}
            </span>
          ) : null}
        </span>
      ) : null}
    </div>
  );
}

/** Every turn and tool call on one clock. Lines fold, filter to errors, and show their facts. */
export function TraceWaterfall({
  title,
  rows,
  root,
  start,
  now,
  live,
  filter,
  defaultFilter = "all",
  onFilterChange,
  renderActions,
  className,
  ...props
}: TraceWaterfallProps) {
  const locale = useLocale();
  const { trackRef, ...trace } = useTraceWaterfall({
    rows,
    root,
    start,
    now,
    filter,
    defaultFilter,
    onFilterChange,
  });
  const state = root?.state ?? rowsState(rows);
  const open = state === "running";
  const follows = live ?? open;
  return (
    <section
      aria-label={title}
      className={cn("@container/trace flex min-w-0 flex-col gap-3", className)}
      data-slot="trace-waterfall"
      {...props}
    >
      <PillGroup
        aria-label={m.ui_trace_charts_filter_label({}, { locale })}
        className="self-start"
        items={filterItems(trace.counts.errors, locale)}
        onChange={trace.changeFilter}
        size="sm"
        value={trace.filter}
      />
      {trace.lines.length === 0 ? (
        <p className="m-0 py-4 text-small-body text-muted-foreground">
          {trace.filter === "errors"
            ? NO_ERRORS_TEXT[callCoverage(rows)]({}, { locale })
            : m.ui_trace_charts_no_turns({}, { locale })}
        </p>
      ) : (
        <div className="min-w-0 rounded-lg bg-card shadow-card">
          <WaterfallHead
            live={follows}
            locale={locale}
            state={state}
            subject={root?.label}
            title={title}
          />
          <WaterfallStats counts={trace.counts} locale={locale} />
          <div
            className="relative pb-4"
            style={{ "--trace-now": `${axisPercent(trace.axis, now)}%` } as CSSProperties}
          >
            <WaterfallGrid
              axis={trace.axis}
              layerRef={trackRef}
              live={follows}
              locale={locale}
              now={now}
              open={open}
              width={trace.trackWidth}
            />
            <div
              aria-hidden="true"
              className="flex h-7.5 items-center border-b border-line-soft pl-4 text-meta text-muted-foreground"
            >
              <span className="@max-[560px]/trace:hidden">
                {m.ui_trace_charts_axis({}, { locale })}
              </span>
            </div>
            <div {...trace.treeProps} aria-label={title} className="relative pt-1" role="tree">
              {trace.lines.map(line => {
                const { node } = line;
                const longest = node.id === trace.longest;
                const width = trace.trackWidth;
                // Only the words of an open line can change with the clock.
                const at = reachesNow(node) ? now : node.start;
                return (
                  <TraceWaterfallLine
                    {...lineTag(node, { axis: trace.axis, width, now: at, locale, longest })}
                    axis={trace.axis}
                    key={node.id}
                    line={line}
                    locale={locale}
                    longest={longest}
                    onSelect={trace.toggleDetails}
                    onToggle={trace.toggleLine}
                    registerLine={trace.registerLine}
                    selected={node.id === trace.details?.node.id}
                    tabStop={node.id === trace.tabStop}
                  />
                );
              })}
            </div>
          </div>
          <TraceWaterfallDetails
            details={trace.details}
            locale={locale}
            now={now}
            onClose={trace.closeDetails}
            onDismiss={trace.dismissDetails}
            renderActions={renderActions}
          />
        </div>
      )}
    </section>
  );
}
