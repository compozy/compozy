"use client";

import * as m from "@compozy/i18n/messages/ui_run_charts";
import { useLocale } from "@compozy/i18n/react";
import { useId } from "react";

import { useMeasure } from "../../../hooks/use-measure";
import { Hourglass } from "../../../icons";
import { cn } from "../../../lib/utils";
import { useRovingItems } from "./hooks/use-roving-items";
import { formatChartNames } from "./shared/format";
import {
  WAIT_CARD_H,
  buildWaitsLayout,
  measureWaits,
  type PlacedNode,
  type WaitsGeometry,
  type WaitsMapLink,
  type WaitsMapNode,
} from "./waits-map-model";

export type { WaitsMapLink, WaitsMapNode } from "./waits-map-model";

export interface WaitsMapProps {
  nodes: readonly WaitsMapNode[];
  links: readonly WaitsMapLink[];
  /** The default is "Who waits for whom". */
  title?: string;
  onSelect?: (id: string) => void;
  className?: string;
}

/** Used until the first measurement. */
const FALLBACK_W = 560;

interface WaitCardProps {
  item: PlacedNode;
  index: number;
  tabIndex: 0 | -1;
  onSelect?: (id: string) => void;
}

function WaitCard({ item, index, tabIndex, onSelect }: WaitCardProps) {
  const { node, blocked } = item;
  return (
    <button
      className={cn(
        "flex size-full flex-col justify-center gap-1 rounded-md bg-surface-2 px-3 text-left outline-none",
        "transition-colors duration-fast ease-out hover:bg-elevated focus-visible:shadow-focus-ring",
        blocked && "ring-1 ring-attn/50 ring-inset"
      )}
      data-blocked={blocked ? "true" : undefined}
      data-rove={index}
      onClick={() => onSelect?.(node.id)}
      tabIndex={tabIndex}
      title={`${node.title}. ${node.text}`}
      type="button"
    >
      <span className="flex min-w-0 items-center gap-2">
        {node.mark ? (
          <span aria-hidden="true" className="flex shrink-0 items-center">
            {node.mark}
          </span>
        ) : null}
        <span className="min-w-0 flex-1 truncate text-small-body font-medium text-fg-strong">
          {node.title}
        </span>
      </span>
      <span className="line-clamp-2 text-meta/4 text-muted-foreground">
        {node.lead ? <span className="text-fg tabular-nums">{node.lead}</span> : null}
        {node.lead ? " · " : null}
        {node.text}
      </span>
    </button>
  );
}

function WaitLines({ paths }: { paths: WaitsGeometry["paths"] }) {
  const arrow = useId();
  return (
    <svg aria-hidden="true" className="absolute inset-0 size-full overflow-visible">
      <defs>
        <marker
          id={arrow}
          markerHeight="7"
          markerWidth="7"
          orient="auto-start-reverse"
          refX="6"
          refY="3.5"
        >
          <path
            d="M1 1 6 3.5 1 6"
            fill="none"
            stroke="context-stroke"
            strokeLinecap="round"
            strokeWidth="1.25"
          />
        </marker>
      </defs>
      {paths.map(({ id, d, mutual, blocked }) => (
        <path
          className={cn("fill-none", blocked ? "stroke-attn" : "stroke-muted-foreground")}
          d={d}
          key={id}
          markerEnd={`url(#${arrow})`}
          markerStart={mutual ? `url(#${arrow})` : undefined}
          strokeDasharray={blocked ? undefined : "4 4"}
          strokeWidth="1.5"
        />
      ))}
    </svg>
  );
}

/**
 * Who waits for whom. Each node stands to the left of the one it needs. A loop gets the attention
 * color, because nobody in it can continue alone. It renders nothing when nobody waits.
 */
export function WaitsMap({ nodes, links, title, onSelect, className }: WaitsMapProps) {
  const locale = useLocale();
  const [measureRef, bounds] = useMeasure<HTMLUListElement>();
  const layout = buildWaitsLayout(nodes, links);
  const { tabIndexFor, rovingProps } = useRovingItems(layout.nodes.length);
  if (layout.waiting === 0) return null;
  const { stacked, boxes, paths, cardWidth, height } = measureWaits(
    layout,
    bounds.width || FALLBACK_W
  );
  const heading = title ?? m.ui_run_charts_waits_title({}, { locale });

  return (
    <section
      aria-label={heading}
      className={cn("flex min-w-0 flex-col gap-3 rounded-lg bg-card p-4 shadow-card", className)}
      data-slot="waits-map"
    >
      <header className="flex min-h-7 items-center gap-2">
        <Hourglass aria-hidden="true" className="size-4 shrink-0 text-muted-foreground" />
        <h3 className="m-0 min-w-0 truncate text-small-body font-medium text-fg-strong">
          {heading}
        </h3>
        <span className="text-meta text-muted-foreground tabular-nums">{layout.waiting}</span>
      </header>
      <div className="relative">
        {stacked ? null : <WaitLines paths={paths} />}
        <ul
          {...rovingProps}
          aria-label={heading}
          className={cn("relative m-0 list-none p-0", stacked && "flex flex-col gap-2")}
          ref={measureRef}
          style={stacked ? undefined : { height }}
        >
          {layout.nodes.map((item, index) => {
            const box = boxes.get(item.node.id);
            return (
              <li
                className={box ? "absolute" : "flex flex-col gap-1"}
                key={item.node.id}
                style={box ? { ...box, width: cardWidth, height: WAIT_CARD_H } : undefined}
              >
                <div style={{ height: WAIT_CARD_H }}>
                  <WaitCard
                    index={index}
                    item={item}
                    onSelect={onSelect}
                    tabIndex={tabIndexFor(index)}
                  />
                </div>
                {item.waitsFor.length > 0 ? (
                  <span className={stacked ? "pl-3 text-micro text-subtle" : "sr-only"}>
                    {m.ui_run_charts_waits_for(
                      { names: formatChartNames(item.waitsFor, locale) },
                      { locale }
                    )}
                  </span>
                ) : null}
              </li>
            );
          })}
        </ul>
      </div>
    </section>
  );
}
