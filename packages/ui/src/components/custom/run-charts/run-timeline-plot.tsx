import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/ui_run_charts";
import type { CSSProperties } from "react";

import { cn } from "../../../lib/utils";
import {
  edgeStopId,
  itemAt,
  spanPhase,
  spanShape,
  spanStopId,
  type PlacedEdge,
  type PlacedSpan,
  type RunSpanState,
  type SpanShape,
  type TimelineLayout,
} from "./run-timeline-model";
import { describeEdge, describeSpan, describeSpanTime, spanStateWord } from "./run-timeline-text";
import { runChartColor } from "./shared/chart-color";
import { ChartTip } from "./shared/chart-tip";
import { formatChartClock } from "./shared/format";
import { timeToX, type TimeScale } from "./shared/time-scale";

const EDGE_HIT_W = 10;
/** A label needs this much room inside its step. */
const LABEL_MIN_W = 40;
const DOT_R = 2.5;
/** The open steps end at the playhead. The plot sets this variable, so a frame changes one element. */
const HEAD = "var(--timeline-head)";
const OPEN_CLIP = `inset(-4px calc(100% - ${HEAD}) -4px -4px)`;

const STATE_COLOR: Record<Exclude<RunSpanState, "work">, string> = {
  wait: "var(--color-muted-foreground)",
  attention: "var(--color-attn)",
  failed: "var(--color-destructive)",
};

function spanColor({ span, lane }: PlacedSpan): string {
  return span.state === "work" ? runChartColor(lane.color) : STATE_COLOR[span.state];
}

/** A fill that fades to the baseline. One gradient for each color that the layout uses. */
function gradientId(prefix: string, color: string): string {
  return `${prefix}-${color.replace(/[^a-z0-9]/gi, "")}`;
}

export function TimelineGradients({ id, layout }: { id: string; layout: TimelineLayout }) {
  const colors = [...new Set(layout.spans.map(spanColor))];
  return (
    <svg aria-hidden="true" className="absolute size-0">
      <defs>
        {colors.map(color => (
          <linearGradient id={gradientId(id, color)} key={color} x1="0" x2="0" y1="0" y2="1">
            <stop offset="0" stopColor={color} stopOpacity="0.2" />
            <stop offset="1" stopColor={color} stopOpacity="0.03" />
          </linearGradient>
        ))}
      </defs>
    </svg>
  );
}

interface SpanPartProps {
  item: PlacedSpan;
  shape: SpanShape;
  /** Without an end at the moment. The step then reaches the playhead. */
  open: boolean;
}

function SpanStep({ item, shape, open, gradients }: SpanPartProps & { gradients: string }) {
  const { state } = item.span;
  const color = spanColor(item);
  return (
    <svg
      aria-hidden="true"
      className="pointer-events-none absolute inset-0 size-full overflow-visible"
      style={{ clipPath: open ? OPEN_CLIP : undefined }}
    >
      <path d={shape.area} fill={`url(#${gradientId(gradients, color)})`} />
      <path
        d={shape.line}
        fill="none"
        stroke={color}
        strokeDasharray={state === "wait" || state === "attention" ? "3 3" : undefined}
        strokeLinecap="round"
        strokeLinejoin="round"
        strokeWidth="1.5"
      />
    </svg>
  );
}

/** The dot at the end of an open step. It pulses only while the run is live. */
function SpanDot({ item, pulse }: { item: PlacedSpan; pulse: boolean }) {
  const color = spanColor(item);
  return (
    <svg
      aria-hidden="true"
      className="pointer-events-none absolute left-0 size-px overflow-visible"
      style={{ top: item.y, transform: `translateX(${HEAD})` }}
    >
      {pulse ? (
        <circle
          className="origin-center animate-ping opacity-45 [transform-box:fill-box] motion-reduce:hidden"
          fill={color}
          r={3}
        />
      ) : null}
      <circle className="stroke-card" fill={color} r={3} strokeWidth="1.5" />
    </svg>
  );
}

function SpanLabel({ item, shape, open }: SpanPartProps) {
  const locale = useLocale();
  const { state, label } = item.span;
  if (shape.x1 - shape.x0 <= LABEL_MIN_W) return null;
  return (
    <span
      className={cn(
        "absolute right-1.5 left-1.5 truncate",
        open && "hidden @min-[2.5rem]/step:block",
        state === "wait"
          ? "top-[3px] text-micro/3.5 text-muted-foreground"
          : "top-1.5 text-micro/4 font-medium text-[color-mix(in_srgb,var(--span)_72%,var(--color-fg-strong))]"
      )}
    >
      {label ?? spanStateWord(state, locale)}
    </span>
  );
}

interface SpanButtonProps extends SpanPartProps {
  selected: boolean;
  tabStop: boolean;
}

function SpanButton({ item, shape, open, selected, tabStop }: SpanButtonProps) {
  const locale = useLocale();
  const { span, y, base } = item;
  const { x0, x1 } = shape;
  return (
    <button
      aria-label={describeSpan(item, open, locale)}
      aria-pressed={selected}
      className={cn(
        "absolute z-10 cursor-pointer overflow-hidden rounded-t-xxs text-left focus-visible:shadow-focus-ring",
        open && "@container/step",
        selected
          ? "bg-[color-mix(in_srgb,var(--span)_18%,transparent)] outline-[1.5px] -outline-offset-[1.5px] outline-solid"
          : "outline-none"
      )}
      data-selected={selected ? "true" : undefined}
      data-state={span.state}
      data-stop={spanStopId(span.id)}
      style={{
        left: x0,
        top: y - 3,
        width: open ? `max(4px, calc(${HEAD} - ${x0}px))` : Math.max(4, x1 - x0),
        height: base - y + 3,
        outlineColor: selected ? spanColor(item) : undefined,
      }}
      tabIndex={tabStop ? 0 : -1}
      type="button"
    >
      <SpanLabel item={item} open={open} shape={shape} />
    </button>
  );
}

interface TimelineSpanProps {
  item: PlacedSpan;
  scale: TimeScale;
  /** Without an end at the moment. The step then reaches the playhead. */
  open: boolean;
  gradients: string;
  selected: boolean;
  dim: boolean;
  tabStop: boolean;
  /** Draws the dot at the end of an open step. */
  dot: boolean;
  /** The dot pulses only while the run is live. */
  pulse: boolean;
}

function TimelineSpan({
  item,
  scale,
  open,
  gradients,
  selected,
  dim,
  tabStop,
  dot,
  pulse,
}: TimelineSpanProps) {
  const shape = spanShape(item, scale, open ? scale.to : (item.to ?? item.from), open);
  return (
    <li
      className={cn("transition-opacity duration-base ease-out", dim && "opacity-30")}
      style={{ "--span": spanColor(item) } as CSSProperties}
    >
      <SpanStep gradients={gradients} item={item} open={open} shape={shape} />
      {dot && open ? <SpanDot item={item} pulse={pulse} /> : null}
      <SpanButton item={item} open={open} selected={selected} shape={shape} tabStop={tabStop} />
    </li>
  );
}

interface TimelineEdgeProps {
  item: PlacedEdge;
  scale: TimeScale;
  dim: boolean;
  shown: boolean;
  tabStop: boolean;
}

function TimelineEdge({ item, scale, dim, shown, tabStop }: TimelineEdgeProps) {
  const locale = useLocale();
  const { edge, source, y1, y2 } = item;
  const x = timeToX(scale, edge.at);
  const top = Math.min(y1, y2);
  const color = runChartColor(source.color);
  return (
    <li
      className={cn(
        "transition-opacity duration-base ease-out starting:opacity-0",
        dim && "opacity-30"
      )}
    >
      <svg
        aria-hidden="true"
        className="pointer-events-none absolute inset-0 size-full overflow-visible"
      >
        <line
          className={shown ? "opacity-100" : "opacity-40"}
          stroke={color}
          strokeDasharray="3 3"
          strokeWidth={shown ? 1.5 : 1}
          x1={x}
          x2={x}
          y1={y1}
          y2={y2}
        />
        <circle className="fill-card" cx={x} cy={y2} r={DOT_R} stroke={color} strokeWidth="1.25" />
      </svg>
      <button
        aria-label={describeEdge(item, locale)}
        className="absolute z-10 cursor-pointer rounded-xxs outline-none focus-visible:shadow-focus-ring"
        data-stop={edgeStopId(edge.id)}
        style={{
          left: x - EDGE_HIT_W / 2,
          top: top - 4,
          width: EDGE_HIT_W,
          height: Math.abs(y2 - y1) + 8,
        }}
        tabIndex={tabStop ? 0 : -1}
        type="button"
      />
    </li>
  );
}

export interface TimelineLayerProps {
  layout: TimelineLayout;
  scale: TimeScale;
  moment: number;
  gradients: string;
  selectedId: string | null;
  shownId: string | null;
  tabStopId: string | null;
}

/** The items that cannot change until the next moment. A frame of the clock skips this layer. */
export function TimelineSettled({
  layout,
  scale,
  moment,
  gradients,
  selectedId,
  shownId,
  tabStopId,
}: TimelineLayerProps) {
  return (
    <>
      {layout.spans.map(item => {
        if (spanPhase(item, moment) !== "done") return null;
        const stop = spanStopId(item.span.id);
        return (
          <TimelineSpan
            dim={shownId !== null && shownId !== stop}
            dot={false}
            gradients={gradients}
            item={item}
            key={item.span.id}
            open={false}
            pulse={false}
            scale={scale}
            selected={selectedId === item.span.id}
            tabStop={tabStopId === stop}
          />
        );
      })}
      {layout.edges.map(item => {
        if (item.edge.at > moment) return null;
        const stop = edgeStopId(item.edge.id);
        return (
          <TimelineEdge
            dim={shownId !== null && shownId !== stop}
            item={item}
            key={item.edge.id}
            scale={scale}
            shown={shownId === stop}
            tabStop={tabStopId === stop}
          />
        );
      })}
    </>
  );
}

export interface TimelineOpenProps extends TimelineLayerProps {
  /** A run without a clock has no playhead. An open step then runs to the end of the range. */
  clock: boolean;
  live: boolean;
}

/** The steps that are open at the clock position. CSS moves their ends with the playhead. */
export function TimelineOpen({
  layout,
  scale,
  moment,
  gradients,
  selectedId,
  shownId,
  tabStopId,
  clock,
  live,
}: TimelineOpenProps) {
  return (
    <>
      {layout.spans.map(item => {
        if (spanPhase(item, moment) !== "open") return null;
        const stop = spanStopId(item.span.id);
        return (
          <TimelineSpan
            dim={shownId !== null && shownId !== stop}
            dot={clock}
            gradients={gradients}
            item={itemAt(item, moment)}
            key={item.span.id}
            open
            pulse={live}
            scale={scale}
            selected={selectedId === item.span.id}
            tabStop={tabStopId === stop}
          />
        );
      })}
    </>
  );
}

export interface TimelineTipProps {
  layout: TimelineLayout;
  scale: TimeScale;
  moment: number;
  position: number | undefined;
  shownId: string | null;
}

type TipPartProps<Item> = Omit<TimelineTipProps, "shownId"> & { item: Item };

function SpanTip({ item, layout, scale, moment, position }: TipPartProps<PlacedSpan>) {
  const locale = useLocale();
  const open = spanPhase(item, moment) === "open";
  const end = open ? (position ?? scale.to) : (item.to ?? item.from);
  const { span, lane } = itemAt(item, moment);
  return (
    <ChartTip
      anchor={{
        x: (timeToX(scale, item.from) + timeToX(scale, end)) / 2,
        top: item.y,
        bottom: item.base,
      }}
      plotHeight={layout.height}
      plotWidth={scale.width}
    >
      <span className="flex min-w-0 items-center gap-2">
        {lane.mark ? <span className="shrink-0">{lane.mark}</span> : null}
        <span className="min-w-0 flex-1 truncate font-medium text-fg-strong">{lane.title}</span>
        <span
          className="shrink-0 text-micro font-medium"
          style={{ color: span.state === "work" ? undefined : spanColor(item) }}
        >
          {spanStateWord(span.state, locale)}
        </span>
      </span>
      {span.label ? <span className="line-clamp-3 text-fg">{span.label}</span> : null}
      <span className="text-micro/4 tabular-nums">{describeSpanTime(item, end, open, locale)}</span>
    </ChartTip>
  );
}

function EdgeTip({
  item,
  layout,
  scale,
}: Pick<TipPartProps<PlacedEdge>, "item" | "layout" | "scale">) {
  const locale = useLocale();
  const { edge, source, target, y1, y2 } = item;
  return (
    <ChartTip
      anchor={{ x: timeToX(scale, edge.at), top: Math.min(y1, y2), bottom: Math.max(y1, y2) }}
      plotHeight={layout.height}
      plotWidth={scale.width}
    >
      <span className="font-medium wrap-anywhere text-fg-strong">
        {source.title} <span className="font-normal text-muted-foreground">→</span> {target.title}
      </span>
      {edge.label ? <span className="line-clamp-3 text-fg">{edge.label}</span> : null}
      <span className="text-micro/4 tabular-nums">
        {m.ui_run_charts_edge_time({ time: formatChartClock(edge.at, locale) }, { locale })}
      </span>
    </ChartTip>
  );
}

/** The card of the item under the pointer or the focus: who, what, when and how long. */
export function TimelineTip({ shownId, ...tip }: TimelineTipProps) {
  const { layout, scale } = tip;
  if (shownId === null) return null;
  const span = layout.spans.find(item => spanStopId(item.span.id) === shownId);
  if (span) return <SpanTip {...tip} item={span} />;
  const edge = layout.edges.find(item => edgeStopId(item.edge.id) === shownId);
  return edge ? <EdgeTip item={edge} layout={layout} scale={scale} /> : null;
}
