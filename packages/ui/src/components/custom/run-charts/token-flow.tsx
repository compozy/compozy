/**
 * Ported from the affectUI component "token-flow" (clean style).
 * Copyright of the original design: affectUI. Used with permission of the licence owner.
 */
"use client";

import * as m from "@compozy/i18n/messages/ui_run_charts";
import { useLocale } from "@compozy/i18n/react";
import { useReducedMotionConfig } from "motion/react";
import { useId } from "react";

import { useMeasure } from "../../../hooks/use-measure";
import { Coins } from "../../../icons";
import { cn } from "../../../lib/utils";
import { NumberTicker } from "../number-ticker";
import { useTokenFlow } from "./hooks/use-token-flow";
import { formatChartCount, formatChartNames } from "./shared/format";
import { layoutTokenFlow } from "./token-flow-layout";
import {
  buildTokenFlow,
  litLinks,
  type FlowGraph,
  type TokenFlowEntry,
  type TokenFlowNode,
} from "./token-flow-model";
import { FlowBands, FlowCard, FlowDetail } from "./token-flow-parts";

export type { TokenFlowEntry, TokenFlowNode, TokenFlowUse } from "./token-flow-model";

export interface TokenFlowProps {
  title: string;
  /** Where the tokens come from, for example the groups. */
  sources: readonly TokenFlowNode[];
  models: readonly TokenFlowNode[];
  /** What the tokens paid for, for example finished and open work. */
  outcomes: readonly TokenFlowNode[];
  entries: readonly TokenFlowEntry[];
  /** The run has more entries than these, so the total is only their sum. */
  incomplete?: boolean;
  /** Light runs along the bands while the run is live. */
  live?: boolean;
  /** Smallest height that the cards can use, in pixels. */
  height?: number;
  className?: string;
}

/** Used until the first measurement. */
const FALLBACK_W = 640;

function TokenFlowHead({
  title,
  graph,
  incomplete,
}: {
  title: string;
  graph: FlowGraph;
  incomplete: boolean;
}) {
  const locale = useLocale();
  const { total, missing } = graph;
  return (
    <header className="flex min-w-0 flex-col gap-1">
      <h3 className="m-0 flex min-h-7 min-w-0 items-center gap-2 text-small-body font-medium text-fg-strong">
        <Coins aria-hidden="true" className="size-4 shrink-0 text-brand" />
        <span className="min-w-0 truncate">{title}</span>
      </h3>
      {total > 0 ? (
        <p className="m-0 flex flex-wrap items-baseline gap-x-1.5 gap-y-1 text-meta text-muted-foreground">
          <NumberTicker
            className="text-heading font-medium text-fg-strong"
            format={value => formatChartCount(value, locale)}
            value={total}
          />
          {total === 1
            ? m.ui_run_charts_tokens_unit_one({}, { locale })
            : m.ui_run_charts_tokens_unit_many({}, { locale })}
          {incomplete || missing.length > 0 ? (
            <span className="ml-1.5 rounded-xs bg-attn-tint px-1.5 py-0.5 text-micro font-medium text-attn">
              {m.ui_run_charts_tokens_incomplete({}, { locale })}
            </span>
          ) : null}
        </p>
      ) : null}
      {missing.length > 0 ? (
        <p className="m-0 text-meta wrap-anywhere text-muted-foreground">
          {m.ui_run_charts_tokens_missing({ names: formatChartNames(missing, locale) }, { locale })}
        </p>
      ) : null}
    </header>
  );
}

/**
 * Where the tokens went: from a source, through a model, to an outcome. Each band is as thick as its
 * tokens. A card lights its path, and a click or Enter opens its details.
 */
export function TokenFlow({
  title,
  sources,
  models,
  outcomes,
  entries,
  incomplete = false,
  live = false,
  height = 320,
  className,
}: TokenFlowProps) {
  const locale = useLocale();
  const id = useId();
  const still = useReducedMotionConfig() === true;
  const [measureRef, bounds] = useMeasure<HTMLDivElement>();
  const unknownModel = m.ui_run_charts_tokens_unknown_model({}, { locale });
  const graph = buildTokenFlow({ sources, models, outcomes, entries, unknownModel });
  const layout =
    graph.total > 0 ? layoutTokenFlow(graph, bounds.width || FALLBACK_W, height) : null;
  const { activeKey, pinnedKey, tabStopKey, plotProps } = useTokenFlow(graph, layout);
  const lit = litLinks(graph, activeKey);
  const litNodes = new Set(
    graph.links.flatMap(link => (lit.has(link.key) ? [link.from, link.to] : []))
  );
  const pinned = graph.nodes.find(node => node.key === pinnedKey);

  return (
    <section
      aria-label={title}
      className={cn("flex min-w-0 flex-col gap-3 py-2", className)}
      data-slot="token-flow"
    >
      <TokenFlowHead graph={graph} incomplete={incomplete} title={title} />
      {layout ? (
        <div className="min-w-0" ref={measureRef}>
          <div
            {...plotProps}
            className="relative isolate"
            data-slot="token-flow-plot"
            style={{ width: layout.width, height: layout.height }}
          >
            <FlowBands
              active={activeKey !== null}
              graph={graph}
              id={id}
              layout={layout}
              lit={lit}
              still={still}
              wave={live && !still}
            />
            <ul
              aria-label={m.ui_run_charts_tokens_plot({ title }, { locale })}
              className="m-0 list-none p-0"
            >
              {graph.nodes.map(node => {
                const box = layout.boxes.get(node.key);
                return box ? (
                  <li key={node.key}>
                    <FlowCard
                      box={box}
                      compact={layout.compact}
                      dim={activeKey !== null && !litNodes.has(node.key)}
                      graph={graph}
                      node={node}
                      open={pinnedKey === node.key}
                      slim={layout.slim.has(node.column)}
                      tabStop={tabStopKey === node.key}
                    />
                  </li>
                ) : null;
              })}
            </ul>
            {pinned ? <FlowDetail graph={graph} layout={layout} node={pinned} /> : null}
          </div>
        </div>
      ) : (
        <p className="m-0 py-3 text-small-body text-muted-foreground">
          {m.ui_run_charts_tokens_empty({}, { locale })}
        </p>
      )}
    </section>
  );
}
