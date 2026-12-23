/** Every connection as text: the keyboard route to the canvas, and all of it in a narrow window. */
import * as m from "@compozy/i18n/messages/cases";
import { useLocale } from "@compozy/i18n/react";
import { ArrowRight } from "@compozy/ui/icons";
import { useState } from "react";

import { Button, cn, Eyebrow } from "@compozy/ui";

import { number } from "../case-tracking-shared/format";
import { EvidenceLine, OutcomeCounts } from "../case-tracking-shared/marks";
import type { Case, GraphEdge, GraphNode } from "../case-tracking-shared/model";
import { NodeFace } from "./graph-elements";
import {
  edgeCount,
  edgeEnds,
  edgeEvidence,
  edgeLabel,
  nodeFacts,
  nodeLabel,
  nodeName,
  nodeOutcomes,
  positionText,
} from "./graph-text";

const SHOWN = 4;

function End({ data, node, wrap }: { data: Case; node: GraphNode | undefined; wrap: boolean }) {
  const locale = useLocale();
  if (!node) return <span />;
  const name = nodeName(data, node, locale);
  return (
    <span className="flex min-w-0 items-center gap-1.5">
      <NodeFace node={node} size={18} />
      <span className={wrap ? "min-w-0 wrap-anywhere" : "truncate"} title={name}>
        {name}
      </span>
    </span>
  );
}

function ConnectionRow({
  data,
  edge,
  stacked,
  selected,
  onPick,
}: {
  data: Case;
  edge: GraphEdge;
  stacked: boolean;
  selected: boolean;
  onPick: () => void;
}) {
  const locale = useLocale();
  const { from, to } = edgeEnds(data, edge);
  const count = (
    <span className="text-muted-foreground tabular-nums">{edgeCount(edge, locale)}</span>
  );
  const evidence = (
    <span className="flex items-center gap-2 text-xs text-muted-foreground">
      <EvidenceLine evidence={edge.evidence} />
      <span className="min-w-0">{edgeEvidence(edge, locale)}</span>
    </span>
  );
  return (
    <button
      aria-label={edgeLabel(data, edge, locale)}
      aria-pressed={selected}
      className={cn(
        "min-w-0 rounded-xs px-1.5 py-2 text-left text-small-body text-fg outline-none hover:bg-canvas-soft focus-visible:shadow-focus-ring aria-pressed:bg-surface-2",
        stacked
          ? "flex flex-col gap-1"
          : "grid grid-cols-[minmax(0,1fr)_auto_minmax(0,1fr)_minmax(0,0.6fr)_minmax(0,0.6fr)] items-center gap-3"
      )}
      data-nav={edge.id}
      onClick={onPick}
      type="button"
    >
      {stacked ? (
        <>
          <span className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1">
            <End data={data} node={from} wrap />
            <ArrowRight aria-hidden="true" className="size-3.5 shrink-0 text-subtle" />
            <End data={data} node={to} wrap />
          </span>
          <span className="flex flex-wrap items-center gap-x-3 gap-y-0.5 text-xs">
            {count}
            {evidence}
          </span>
        </>
      ) : (
        <>
          <End data={data} node={from} wrap={false} />
          <ArrowRight aria-hidden="true" className="size-3.5 text-subtle" />
          <End data={data} node={to} wrap={false} />
          {count}
          {evidence}
        </>
      )}
    </button>
  );
}

export function GraphConnections({
  data,
  narrow,
  stacked,
  picked,
  onPick,
}: {
  data: Case;
  /** No canvas above: the list shows every connection. */
  narrow: boolean;
  /** No room for one line. */
  stacked: boolean;
  picked: string | null;
  onPick: (id: string) => void;
}) {
  const locale = useLocale();
  const [all, setAll] = useState(false);
  const ranked = data.graph.edges.toSorted((a, b) => b.count - a.count);
  const short = !narrow && !all && ranked.length > SHOWN;
  const shown = short ? ranked.slice(0, SHOWN) : ranked;
  // A connection that is selected on the canvas stays in the short list too.
  const extra = short ? ranked.slice(SHOWN).filter(edge => edge.id === picked) : [];
  const alone = ranked.every(edge => edge.kind !== "requests");
  const title = short
    ? m.cases_graph_top({}, { locale })
    : m.cases_graph_connections({}, { locale });
  return (
    <section aria-label={title} className="flex min-w-0 flex-col gap-1">
      <Eyebrow>{title}</Eyebrow>
      {alone ? (
        <p className="m-0 px-1.5 py-1 text-small-body text-muted-foreground">
          {m.cases_graph_alone({}, { locale })}
        </p>
      ) : null}
      {[...shown, ...extra].map(edge => (
        <ConnectionRow
          data={data}
          edge={edge}
          key={edge.id}
          stacked={stacked}
          onPick={() => onPick(edge.id)}
          selected={picked === edge.id}
        />
      ))}
      {short ? (
        <Button
          className="self-start"
          data-nav="show-all"
          onClick={() => setAll(true)}
          size="sm"
          type="button"
          variant="quiet"
        >
          {m.cases_graph_show_all({ count: number(ranked.length, locale) }, { locale })}
        </Button>
      ) : null}
    </section>
  );
}

/** Without a canvas the agents keep every count that a node shows. */
export function GraphAgents({
  data,
  picked,
  onPick,
}: {
  data: Case;
  picked: string | null;
  onPick: (id: string) => void;
}) {
  const locale = useLocale();
  return (
    <section
      aria-label={m.cases_graph_agents({}, { locale })}
      className="flex min-w-0 flex-col gap-1"
    >
      <Eyebrow>{m.cases_graph_agents({}, { locale })}</Eyebrow>
      {data.graph.nodes.map(node => (
        <button
          aria-label={nodeLabel(data, node, locale)}
          aria-pressed={picked === node.id}
          className="flex min-w-0 items-start gap-2.5 rounded-xs px-1.5 py-2 text-left outline-none hover:bg-canvas-soft focus-visible:shadow-focus-ring aria-pressed:bg-surface-2"
          data-nav={node.id}
          key={node.id}
          onClick={() => onPick(node.id)}
          type="button"
        >
          <NodeFace node={node} size={24} />
          <span className="flex min-w-0 flex-1 flex-col gap-0.5">
            <span className="text-small-body font-medium wrap-anywhere text-fg-strong">
              {nodeName(data, node, locale)}
            </span>
            <span className="flex flex-wrap gap-x-3 gap-y-0.5 text-xs text-muted-foreground">
              {nodeFacts(data, node, locale).map(fact => (
                <span key={fact}>{fact}</span>
              ))}
              <OutcomeCounts outcomes={nodeOutcomes(data, node)} />
            </span>
          </span>
          <span className="pt-0.5 text-xs text-subtle tabular-nums">
            {positionText(node, locale)}
          </span>
        </button>
      ))}
    </section>
  );
}
