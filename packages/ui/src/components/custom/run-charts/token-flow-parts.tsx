"use client";

import * as messages from "@compozy/i18n/messages/ui_run_charts";
import { useLocale } from "@compozy/i18n/react";
import { m } from "motion/react";
import type { CSSProperties } from "react";

import { cn } from "../../../lib/utils";
import { formatChartCount, formatChartShare } from "./shared/format";
import { bandPath, type FlowBand, type FlowBox, type FlowLayout } from "./token-flow-layout";
import { flowParts, type FlowGraph, type FlowNode } from "./token-flow-model";
import { describeFlowNode } from "./token-flow-text";

const DETAIL_W = 256;
const DETAIL_ROWS = 3;
const WAVE_SECONDS = 3.8;
const MOVE = { duration: 0.6, ease: [0.32, 0.72, 0.24, 1] } as const;
const STILL = { duration: 0 } as const;

function NodeMark({ node, small = false }: { node: FlowNode; small?: boolean }) {
  if (!node.mark) {
    return (
      <span aria-hidden="true" className="grid size-4.5 shrink-0 place-items-center">
        <span className="size-2.5 rounded-pill" style={{ background: node.color }} />
      </span>
    );
  }
  return (
    <span
      aria-hidden="true"
      className={cn(
        "grid shrink-0 place-items-center",
        node.column === 1 && !small
          ? "size-6 rounded-sm bg-card shadow-card [&>svg]:size-3.5"
          : "size-4.5 [&>svg]:size-4"
      )}
      style={node.column === 1 ? undefined : { color: node.color }}
    >
      {node.mark}
    </span>
  );
}

interface FlowWaveProps {
  id: string;
  width: number;
  height: number;
}

/** Two soft fronts, half a turn apart, so one of them is always on its way to the right. */
function FlowWave({ id, width, height }: FlowWaveProps) {
  const front = Math.round(width * 0.42);
  return (
    <>
      <linearGradient id={`${id}-front`} x1={0} x2={1} y1={0} y2={0}>
        <stop offset="0" stopColor="white" stopOpacity="0" />
        <stop offset="0.55" stopColor="white" stopOpacity="1" />
        <stop offset="1" stopColor="white" stopOpacity="0" />
      </linearGradient>
      <mask height={height} id={`${id}-wave`} maskUnits="userSpaceOnUse" width={width} x={0} y={0}>
        {[0, 0.5].map(turn => (
          <rect
            fill={`url(#${id}-front)`}
            height={height}
            key={turn}
            width={front}
            x={-front}
            y={0}
          >
            <animate
              attributeName="x"
              begin={`${-turn * WAVE_SECONDS}s`}
              dur={`${WAVE_SECONDS}s`}
              from={-front}
              repeatCount="indefinite"
              to={width}
            />
          </rect>
        ))}
      </mask>
    </>
  );
}

function gradientRef(id: string, band: FlowBand, bands: readonly FlowBand[]): string {
  return `${id}-band-${bands.indexOf(band)}`;
}

export interface FlowBandsProps {
  id: string;
  graph: FlowGraph;
  layout: FlowLayout;
  lit: ReadonlyMap<string, number>;
  active: boolean;
  /** Light runs along the bands. */
  wave: boolean;
  still: boolean;
}

/** One band for each path. Its color changes from the color of its start to the one of its end. */
export function FlowBands({ id, graph, layout, lit, active, wave, still }: FlowBandsProps) {
  const { width, height, bands } = layout;
  const colorOf = new Map(graph.nodes.map(node => [node.key, node.color]));
  const linkOf = new Map(graph.links.map(link => [link.key, link]));
  const transition = still ? STILL : MOVE;
  return (
    <svg
      aria-hidden="true"
      className="pointer-events-none absolute inset-0 overflow-visible"
      height={height}
      width={width}
    >
      <defs>
        {bands.map(band => {
          const link = linkOf.get(band.key);
          return (
            <linearGradient
              gradientUnits="userSpaceOnUse"
              id={gradientRef(id, band, bands)}
              key={band.key}
              x1={band.x0}
              x2={band.x1}
              y1={0}
              y2={0}
            >
              <stop offset="0" stopColor={colorOf.get(link?.from ?? "")} />
              <stop offset="1" stopColor={colorOf.get(link?.to ?? "")} />
            </linearGradient>
          );
        })}
        {wave ? <FlowWave height={height} id={id} width={width} /> : null}
      </defs>
      {bands.map(band => {
        const part = lit.get(band.key) ?? 0;
        const paint = `url(#${gradientRef(id, band, bands)})`;
        const d = bandPath(band);
        return (
          <g data-band={band.key} key={band.key}>
            <m.path
              animate={{ d }}
              className={cn(
                "transition-opacity duration-base ease-out",
                active && part < 1 && "opacity-20"
              )}
              fill={paint}
              fillOpacity={active && part === 1 ? 0.42 : 0.25}
              initial={false}
              stroke={paint}
              strokeOpacity={0.6}
              strokeWidth={0.75}
              transition={transition}
            />
            {part > 0 && part < 1 ? (
              <path
                d={bandPath(band, part)}
                fill={paint}
                fillOpacity={0.42}
                stroke={paint}
                strokeOpacity={0.6}
                strokeWidth={0.5}
              />
            ) : null}
            {wave ? (
              <path
                className={cn(active && part === 0 && "opacity-15")}
                d={d}
                fill={paint}
                fillOpacity={0.42}
                mask={`url(#${id}-wave)`}
              />
            ) : null}
          </g>
        );
      })}
    </svg>
  );
}

function ShareBar({ graph, node }: { graph: FlowGraph; node: FlowNode }) {
  const parts =
    node.column === 1 ? flowParts(graph, node.key, "to") : [{ node, tokens: node.tokens }];
  const whole = node.column === 1 ? node.tokens : graph.total;
  return (
    <span
      aria-hidden="true"
      className="flex h-1 min-w-0 flex-1 gap-px overflow-hidden rounded-pill bg-line"
    >
      {parts.map(part => (
        <span
          className="h-full min-w-0.5 rounded-pill opacity-80 transition-[width] duration-slow ease-out"
          key={part.node.key}
          style={{
            width: `${(part.tokens / whole) * 100}%`,
            background: part.node.color,
          }}
        />
      ))}
    </span>
  );
}

export interface FlowCardProps {
  graph: FlowGraph;
  node: FlowNode;
  box: FlowBox;
  compact: boolean;
  slim: boolean;
  dim: boolean;
  open: boolean;
  tabStop: boolean;
}

/** The bar and the share under the tokens of a tall card. */
function FlowCardShare({ graph, node }: Pick<FlowCardProps, "graph" | "node">) {
  const locale = useLocale();
  return (
    <span className="mt-1 flex min-w-0 items-center gap-2">
      <ShareBar graph={graph} node={node} />
      <span className="shrink-0 text-micro/4 text-muted-foreground tabular-nums">
        {messages.ui_run_charts_tokens_share(
          { share: formatChartShare(node.tokens, graph.total, locale) },
          { locale }
        )}
      </span>
    </span>
  );
}

/** Name and tokens: in one line on a slim card, one above the other on the others. */
function FlowCardText({
  graph,
  node,
  compact,
  slim,
}: Pick<FlowCardProps, "graph" | "node" | "compact" | "slim">) {
  const locale = useLocale();
  const text = (
    <>
      <span
        className={cn(
          "min-w-0 truncate text-fg-strong",
          slim || compact ? "text-meta" : "text-small-body",
          node.column === 1 && "font-medium",
          slim && "flex-1"
        )}
      >
        {node.label}
      </span>
      <span className="truncate text-micro/4 text-muted-foreground tabular-nums">
        {formatChartCount(node.tokens, locale)}
      </span>
    </>
  );
  if (slim) return text;
  return (
    <span className="flex min-w-0 flex-1 flex-col">
      {text}
      {compact ? null : <FlowCardShare graph={graph} node={node} />}
    </span>
  );
}

const CARD_PADDING = { icon: "px-1", model: "px-3", node: "px-2.5" } as const;

export function FlowCard({ graph, node, box, compact, slim, dim, open, tabStop }: FlowCardProps) {
  const locale = useLocale();
  const isModel = node.column === 1;
  const iconOnly = compact && !isModel;
  const shape = iconOnly ? "icon" : isModel ? "model" : "node";
  return (
    <button
      aria-expanded={open}
      aria-label={describeFlowNode(graph, node, locale)}
      className={cn(
        "absolute flex cursor-pointer items-center rounded-md bg-surface-2 text-left shadow-card outline-none",
        "transition-[top,height,background-color] duration-slow ease-out hover:bg-elevated focus-visible:shadow-focus-ring motion-reduce:transition-none",
        open && "bg-elevated",
        CARD_PADDING[shape]
      )}
      data-node={node.key}
      style={{ left: box.x, top: box.y, width: box.width, height: box.height }}
      tabIndex={tabStop ? 0 : -1}
      title={node.label}
      type="button"
    >
      <span
        className={cn(
          "flex min-w-0 flex-1 items-center transition-opacity duration-base ease-out",
          iconOnly ? "flex-col gap-0.5" : "gap-2",
          dim && "opacity-40"
        )}
      >
        <NodeMark node={node} />
        {iconOnly ? (
          <span className="truncate text-micro/4 text-muted-foreground tabular-nums">
            {formatChartCount(node.tokens, locale)}
          </span>
        ) : (
          <FlowCardText compact={compact} graph={graph} node={node} slim={slim} />
        )}
      </span>
    </button>
  );
}

function FlowPartList({
  graph,
  node,
  side,
}: {
  graph: FlowGraph;
  node: FlowNode;
  side: "from" | "to";
}) {
  const locale = useLocale();
  const parts = flowParts(graph, node.key, side);
  if (parts.length === 0) return null;
  const more = parts.length - DETAIL_ROWS;
  return (
    <div className="flex flex-col gap-1">
      <span className="text-micro font-medium text-subtle">
        {side === "from"
          ? messages.ui_run_charts_tokens_from({}, { locale })
          : messages.ui_run_charts_tokens_to({}, { locale })}
      </span>
      <ul className="m-0 flex list-none flex-col gap-0.5 p-0">
        {parts.slice(0, DETAIL_ROWS).map(part => (
          <li className="flex h-6 min-w-0 items-center gap-2 text-meta" key={part.node.key}>
            <NodeMark node={part.node} small />
            <span className="min-w-0 flex-1 truncate text-fg" title={part.node.label}>
              {part.node.label}
            </span>
            <span
              aria-hidden="true"
              className="h-1 w-11 shrink-0 overflow-hidden rounded-pill bg-line"
            >
              <span
                className="block h-full rounded-pill opacity-80"
                style={{
                  width: `${Math.max(2, (part.tokens / node.tokens) * 100)}%`,
                  background: part.node.color,
                }}
              />
            </span>
            <span className="min-w-10 shrink-0 text-right text-muted-foreground tabular-nums">
              {formatChartCount(part.tokens, locale)}
            </span>
          </li>
        ))}
      </ul>
      {more > 0 ? (
        <span className="text-micro text-muted-foreground">
          {messages.ui_run_charts_tokens_more({ count: more }, { locale })}
        </span>
      ) : null}
    </div>
  );
}

function detailStyle(node: FlowNode, box: FlowBox, layout: FlowLayout): CSSProperties {
  const width = Math.min(DETAIL_W, layout.width - 16);
  const right = box.x + box.width + 12;
  const left = box.x - 12 - width;
  if (layout.compact || (left < 0 && right + width > layout.width)) {
    const middle = box.x + box.width / 2 - width / 2;
    const x = Math.min(layout.width - width, Math.max(0, middle));
    return { left: x, width, top: box.y + box.height + 8 };
  }
  // The half that has more room takes the details, so their end stays near the plot.
  const isUpper = box.y + box.height / 2 < layout.height / 2;
  const x = node.column === 2 || right + width > layout.width ? left : right;
  return isUpper
    ? { left: x, width, top: box.y }
    : { left: x, width, bottom: layout.height - box.y - box.height };
}

export interface FlowDetailProps {
  graph: FlowGraph;
  node: FlowNode;
  layout: FlowLayout;
}

/** The pinned card: the tokens and share of a node, and its largest parts on both sides. */
export function FlowDetail({ graph, node, layout }: FlowDetailProps) {
  const locale = useLocale();
  const box = layout.boxes.get(node.key);
  if (!box) return null;
  return (
    <div
      className="absolute z-20 flex flex-col gap-2.5 rounded-lg bg-elevated p-3 shadow-overlay outline-none"
      data-slot="token-flow-detail"
      style={detailStyle(node, box, layout)}
      tabIndex={-1}
    >
      <div className="flex min-w-0 items-center gap-2">
        <NodeMark node={node} />
        <span className="min-w-0 flex-1 text-small-body font-medium wrap-anywhere text-fg-strong">
          {node.label}
        </span>
      </div>
      <p className="m-0 flex items-baseline gap-2 border-b border-line-soft pb-2.5 text-meta text-muted-foreground tabular-nums">
        <span className="text-small-body font-medium text-fg-strong">
          {formatChartCount(node.tokens, locale)}
        </span>
        {messages.ui_run_charts_tokens_share(
          { share: formatChartShare(node.tokens, graph.total, locale) },
          { locale }
        )}
      </p>
      <FlowPartList graph={graph} node={node} side="from" />
      <FlowPartList graph={graph} node={node} side="to" />
    </div>
  );
}
