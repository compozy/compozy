/** Every connection as text: the keyboard route to the canvas, and all of it in a narrow window. */
import * as m from "@compozy/i18n/messages/cases";
import { useLocale } from "@compozy/i18n/react";
import { ArrowRight } from "@compozy/ui/icons";
import { useState } from "react";

import { Button, Eyebrow } from "@compozy/ui";

import { GraphLinkEnd, GraphLinkList, GraphLinkRow } from "@/systems/session-panels";

import {
  edgeCount,
  edgeEnds,
  edgeEvidence,
  edgeLabel,
  missingText,
  nodeFacts,
  nodeLabel,
  nodeName,
  nodeOutcomes,
  positionText,
} from "../lib/case-graph";
import { number } from "../lib/format";
import { OutcomeCounts } from "../lib/outcome-counts";
import { evidenceOf, type Case, type GraphEdge, type GraphNode } from "../types";
import { NodeFace } from "./case-graph-elements";
import { EvidenceLine } from "./evidence";

const SHOWN = 4;

const ROW = {
  stacked: "flex flex-col gap-1 px-1.5 py-2 text-small-body text-fg",
  wide: "grid grid-cols-[minmax(0,1fr)_auto_minmax(0,1fr)_minmax(0,0.6fr)_minmax(0,0.6fr)] items-center gap-3 px-1.5 py-2 text-small-body text-fg",
};

function End({ data, node, wrap }: { data: Case; node: GraphNode | undefined; wrap: boolean }) {
  const locale = useLocale();
  if (!node) return <span />;
  return (
    <GraphLinkEnd
      face={<NodeFace node={node} size={18} />}
      name={nodeName(data, node, locale)}
      wrap={wrap}
    />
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
  const ends = (
    <>
      <End data={data} node={from} wrap={stacked} />
      <ArrowRight aria-hidden="true" className="size-3.5 shrink-0 text-subtle" />
      <End data={data} node={to} wrap={stacked} />
    </>
  );
  const facts = (
    <>
      <span className="text-muted-foreground tabular-nums">{edgeCount(edge, locale)}</span>
      <span className="flex flex-wrap items-center gap-x-2 text-xs text-muted-foreground">
        <EvidenceLine evidence={evidenceOf(edge.evidence)} />
        <span className="min-w-0">{edgeEvidence(edge, locale)}</span>
        {edge.on_main_path ? <span>{m.cases_graph_on_path({}, { locale })}</span> : null}
      </span>
    </>
  );
  return (
    <GraphLinkRow
      aria-label={edgeLabel(data, edge, locale)}
      className={stacked ? ROW.stacked : ROW.wide}
      data-nav={edge.id}
      onClick={onPick}
      selected={selected}
    >
      {stacked ? (
        <>
          <span className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1">{ends}</span>
          <span className="flex flex-wrap items-center gap-x-3 gap-y-0.5 text-xs">{facts}</span>
        </>
      ) : (
        <>
          {ends}
          {facts}
        </>
      )}
    </GraphLinkRow>
  );
}

/** A request with no recorded caller reaches no agent, so it has no end to select. */
function LooseRows({ data }: { data: Case }) {
  const locale = useLocale();
  return data.graph.nodes.flatMap(node =>
    node.unknown_callers > 0 ? (
      <p
        className="m-0 flex flex-wrap items-center gap-x-2 gap-y-1 px-1.5 py-1 text-small-body text-muted-foreground"
        key={node.id}
      >
        <EvidenceLine evidence="unknown" />
        <ArrowRight aria-hidden="true" className="size-3.5 shrink-0 text-subtle" />
        <End data={data} node={node} wrap />
        <span>{missingText(node.unknown_callers, locale)}</span>
      </p>
    ) : (
      []
    )
  );
}

export function CaseGraphConnections({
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
  const ranked = [...data.graph.edges].sort((a, b) => b.count - a.count);
  const short = !narrow && !all && ranked.length > SHOWN;
  const shown = short ? ranked.slice(0, SHOWN) : ranked;
  // A connection that is selected on the canvas stays in the short list too.
  const extra = short ? ranked.slice(SHOWN).filter(edge => edge.id === picked) : [];
  const alone = ranked.every(edge => edge.kind !== "requests");
  return (
    <GraphLinkList
      title={short ? m.cases_graph_top({}, { locale }) : m.cases_graph_connections({}, { locale })}
    >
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
          onPick={() => onPick(edge.id)}
          selected={picked === edge.id}
          stacked={stacked}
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
      ) : (
        <LooseRows data={data} />
      )}
    </GraphLinkList>
  );
}

/** Without a canvas the agents keep every count that a node shows. */
export function CaseGraphAgents({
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
              <OutcomeCounts outcomes={nodeOutcomes(node)} />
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
