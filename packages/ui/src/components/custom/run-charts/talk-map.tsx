"use client";

/**
 * Who talks to whom: a link for each pair, stronger with each message.
 * Ported from the AffectUI component "agent-graph", clean style. AffectUI owns the original and its licence.
 */
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/ui_trace_charts";
import { useLocale } from "@compozy/i18n/react";
import type { ComponentProps } from "react";

import { Clock, Network, TriangleAlert } from "../../../icons";
import { cn } from "../../../lib/utils";
import { Pill } from "../pill";
import { useTalkMap } from "./hooks/use-talk-map";
import type { PairEnds } from "./hooks/use-talk-map-focus";
import { TalkMapCounts, TalkMapLines, TalkMapTravel } from "./talk-map-links";
import { TalkMapNode } from "./talk-map-node";
import type { TalkData } from "./talk-model";
import { messageCountText } from "./talk-texts";
import type { RenderTalkMark, TalkNode } from "./talk-types";

const HEIGHT_PX = 600;
const FRESH_MS = 5_000;

export type TalkPairEnds = PairEnds;

export interface TalkMapProps
  extends Omit<ComponentProps<"section">, "children" | "title">, TalkData {
  nodes: readonly TalkNode[];
  renderMark: RenderTalkMark;
  title?: string;
  /** Height of the map in px. More than 14 nodes take at least 720 px. */
  height?: number;
  /** A message counts as new for this time, and travels one time on its link. */
  freshMs?: number;
  selectedPair?: TalkPairEnds | null;
  onSelectPair?: (pair: TalkPairEnds | null) => void;
  onOpenNode?: (id: string) => void;
}

function MapHead({
  title,
  nodes,
  total,
  locale,
}: {
  title: string;
  nodes: readonly TalkNode[];
  total: number;
  locale: Locale;
}) {
  return (
    <header className="flex min-w-0 flex-wrap items-center gap-2">
      <Network aria-hidden="true" className="size-4 shrink-0 text-brand" />
      <h3 className="m-0 text-small-body font-medium text-fg-strong">{title}</h3>
      {nodes.map(node =>
        node.state === "attention" || node.state === "failed" ? (
          <Pill key={node.id} size="sm" tone={node.state === "failed" ? "destructive" : "attn"}>
            {node.state === "failed" ? (
              <TriangleAlert aria-hidden="true" className="size-3" />
            ) : (
              <Clock aria-hidden="true" className="size-3" />
            )}
            {node.state === "failed"
              ? m.ui_trace_charts_has_problem({ name: node.name }, { locale })
              : m.ui_trace_charts_needs_you({ name: node.name }, { locale })}
          </Pill>
        ) : null
      )}
      <span className="ml-auto text-meta text-muted-foreground tabular-nums">
        {messageCountText(total, locale)}
      </span>
    </header>
  );
}

function MapLegend({ self, locale }: { self: boolean; locale: Locale }) {
  const items = [
    { id: "message", color: "bg-brand", text: m.ui_trace_charts_legend_message({}, { locale }) },
    ...(self
      ? [{ id: "self", color: "bg-attn", text: m.ui_trace_charts_legend_self({}, { locale }) }]
      : []),
    {
      id: "problem",
      color: "bg-destructive",
      text: m.ui_trace_charts_message_problem({}, { locale }),
    },
  ];
  return (
    <ul className="m-0 flex list-none flex-wrap justify-center gap-x-3.5 gap-y-1 p-0 px-3 pb-3 text-micro text-muted-foreground">
      {items.map(item => (
        <li className="flex items-center gap-1.5" key={item.id}>
          <span aria-hidden="true" className={cn("h-0.5 w-3.5 rounded-pill", item.color)} />
          {item.text}
        </li>
      ))}
    </ul>
  );
}

/**
 * Participants and the weight of their messages. A link and a node take the keyboard focus, and the
 * arrow keys move between them. `TalkTable` shows the same data as a table.
 */
export function TalkMap({
  nodes,
  messages,
  pairs,
  now,
  renderMark,
  title: providedTitle,
  height = HEIGHT_PX,
  freshMs = FRESH_MS,
  selectedPair = null,
  onSelectPair,
  onOpenNode,
  className,
  ...props
}: TalkMapProps) {
  const locale = useLocale();
  const { stageRef, map } = useTalkMap({
    nodes,
    messages,
    pairs,
    now,
    height,
    freshMs,
    selectedPair,
    onSelectPair,
  });
  const title = providedTitle ?? m.ui_trace_charts_map_title({}, { locale });
  const byId = new Map(nodes.map(node => [node.id, node]));
  if (map.total === 0) {
    return (
      <p className={cn("m-0 py-4 text-small-body text-muted-foreground", className)}>
        {m.ui_trace_charts_no_talk({}, { locale })}
      </p>
    );
  }
  return (
    <section
      aria-label={title}
      className={cn("flex min-w-0 flex-col gap-3", className)}
      data-slot="talk-map"
      {...props}
    >
      <MapHead locale={locale} nodes={nodes} title={title} total={map.total} />
      <div className="@container/map min-w-0 overflow-hidden rounded-lg bg-card shadow-card">
        <div
          className="relative w-full bg-[radial-gradient(circle_at_50%_50%,color-mix(in_srgb,var(--color-brand)_14%,transparent),transparent_36%)]"
          ref={stageRef}
          style={{ height: map.layout.height }}
        >
          <TalkMapLines map={map} nodes={byId} />
          <TalkMapTravel map={map} nodes={byId} />
          {nodes.map(node => {
            const spot = map.layout.spots.get(node.id);
            return spot ? (
              <TalkMapNode
                key={node.id}
                locale={locale}
                map={map}
                messages={messages}
                node={node}
                nodes={byId}
                now={now}
                onOpenNode={onOpenNode}
                renderMark={renderMark}
                spot={spot}
              />
            ) : null;
          })}
          <TalkMapCounts locale={locale} map={map} nodes={byId} />
        </div>
        <MapLegend locale={locale} self={nodes.some(node => node.self)} />
      </div>
    </section>
  );
}
