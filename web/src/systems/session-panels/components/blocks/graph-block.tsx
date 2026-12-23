import * as m from "@compozy/i18n/messages/panels";
import { useLocale } from "@compozy/i18n/react";

import { Button, Empty, cn, PillGroup } from "@compozy/ui";
import { ArrowRight, Network } from "@compozy/ui/icons";
import type { EdgeTypes, NodeTypes } from "@xyflow/react";
import type { Ref } from "react";

import { usePanelGraphBlock, type PanelGraphView } from "../../hooks/use-panel-graph-block";
import { usePanelBlockHost } from "../../hooks/use-panel-block-host";
import { formatGraphWeight } from "../../lib/panel-format";
import {
  panelGraphSheetMentionCount,
  type PanelGraphLayout,
  type PanelGraphSelection,
} from "../../lib/panel-graph-layout";
import { panelGraphNodeTitle, type PanelGraphLink } from "../../lib/panel-graph-links";
import type { PanelBlock, PanelNode } from "../../types";
import { GraphCanvas } from "../graph/graph-canvas";
import { GraphLinkEnd, GraphLinkList, GraphLinkRow } from "../graph/graph-link-list";
import { PanelGraphEdgeView, PanelGraphNodeView } from "./graph-elements";
import { GraphTable } from "./graph-table";
import { GraphMessageSheet } from "./graph-message-sheet";
import { ActivityMember } from "./graph-member";
import { PanelMemberAvatar } from "./panel-member-avatar";

const NODE_TYPES: NodeTypes = { panelNode: PanelGraphNodeView };
const EDGE_TYPES: EdgeTypes = { panelEdge: PanelGraphEdgeView };

/** A keyboard route to the busiest directed links even when the canvas is crowded. */
function GraphRoutes({
  partial,
  links,
  nodes,
  selectedKey,
  onSelect,
}: {
  partial: boolean;
  links: readonly PanelGraphLink[];
  nodes: readonly PanelNode[];
  selectedKey: string | null;
  onSelect: (link: PanelGraphLink) => void;
}) {
  const locale = useLocale();

  const ranked = [...links].sort((a, b) => b.weight - a.weight).slice(0, 4);
  const max = Math.max(1, ranked[0]?.weight ?? 0);
  return (
    <GraphLinkList
      title={
        partial
          ? m.panels_top_links_in_this_window({}, { locale })
          : m.panels_top_links({}, { locale })
      }
    >
      {ranked.map(link => {
        const from = panelGraphNodeTitle(nodes, link.from);
        const to = panelGraphNodeTitle(nodes, link.to);
        const count = formatGraphWeight(link.weight, locale);
        return (
          <GraphLinkRow
            key={link.key}
            selected={selectedKey === link.key}
            aria-label={m.panels_from_to_to_count_unit(
              {
                from,
                to,
                count,
                unit:
                  link.weight === 1
                    ? m.panels_mention({}, { locale })
                    : m.panels_mentions({}, { locale }),
              },
              { locale }
            )}
            className="grid grid-cols-[1fr_auto_1fr_18%_auto] items-center gap-2 py-1.5 text-meta"
            onClick={() => onSelect(link)}
          >
            <GraphLinkEnd face={<PanelMemberAvatar name={from} size={18} />} name={from} />
            <ArrowRight aria-hidden="true" className="size-3.5 text-subtle" />
            <GraphLinkEnd face={<PanelMemberAvatar name={to} size={18} />} name={to} />
            <span aria-hidden="true" className="h-1 rounded-pill bg-surface-2">
              <span
                className={cn(
                  "block h-full rounded-pill",
                  selectedKey === link.key ? "bg-brand-strong" : "bg-brand-strong/75"
                )}
                style={{ width: `${(Math.max(0, link.weight) / max) * 100}%` }}
              />
            </span>
            <span className="min-w-5 text-right font-mono text-micro text-fg-2 tabular-nums">
              {count}
            </span>
          </GraphLinkRow>
        );
      })}
    </GraphLinkList>
  );
}

function SelectionLine({
  paired,
  nodes,
  selection,
  links,
  onOpenSession,
}: {
  paired: boolean;
  nodes: readonly PanelNode[];
  selection: PanelGraphSelection;
  links: readonly PanelGraphLink[];
  onOpenSession?: (sessionId: string) => void;
}) {
  const locale = useLocale();

  const { inspectMember } = usePanelBlockHost();
  const link = links.find(entry => entry.key === selection.edgeKey);
  const node = nodes.find(entry => entry.id === selection.nodeId);
  if (!link && !node) return null;
  const sessionId = node?.session_id;
  if (paired && !inspectMember) return null;
  if (inspectMember) {
    const members = link ? nodes.filter(n => n.id === link.from || n.id === link.to) : [node];
    return (
      <div className="flex flex-wrap items-center gap-3 text-meta empty:hidden">
        {members.map(member => (
          <ActivityMember key={member?.id} member={member} />
        ))}
      </div>
    );
  }
  return (
    <div
      className="flex items-center justify-between gap-2 border-t border-line-soft pt-2 text-meta"
      role="status"
    >
      <span className="min-w-0 truncate font-medium text-fg-strong">
        {link
          ? `${panelGraphNodeTitle(nodes, link.from)} → ${panelGraphNodeTitle(nodes, link.to)}`
          : node?.title}
      </span>
      {link ? (
        <span className="shrink-0 text-micro text-subtle tabular-nums">
          {formatGraphWeight(link.weight, locale)}
        </span>
      ) : sessionId && onOpenSession ? (
        <Button onClick={() => onOpenSession(sessionId)} size="xs" type="button" variant="quiet">
          {m.panels_open_session({}, { locale })}
        </Button>
      ) : null}
    </div>
  );
}

function plural(count: number, one: string, many: string): string {
  return `${count} ${count === 1 ? one : many}`;
}

function GraphViewBar({
  view,
  onViewChange,
  nodeCount,
  layout,
}: {
  view: PanelGraphView;
  onViewChange: (view: PanelGraphView) => void;
  nodeCount: number;
  layout: PanelGraphLayout;
}) {
  const locale = useLocale();
  const viewItems: ReadonlyArray<{ value: PanelGraphView; label: string }> = [
    { value: "graph", label: m.panels_graph({}, { locale }) },
    { value: "table", label: m.panels_table({}, { locale }) },
  ];

  return (
    <div className="flex flex-wrap items-center justify-between gap-2">
      <PillGroup
        aria-label={m.panels_graph_view({}, { locale })}
        items={viewItems}
        onChange={onViewChange}
        size="sm"
        value={view}
      />
      <span className="text-micro text-subtle tabular-nums">
        {plural(nodeCount, m.panels_node({}, { locale }), m.panels_nodes({}, { locale }))} ·{" "}
        {plural(
          layout.links.length,
          m.panels_link({}, { locale }),
          m.panels_links_count({}, { locale })
        )}
        {layout.compact ? m.panels_compact({}, { locale }) : ""}
      </span>
    </div>
  );
}

function PanelCanvas({
  label,
  layout,
  canvasWidth,
  measureRef,
  onSelectLink,
  onSelectNode,
  onHoverNode,
  onClear,
}: {
  label: string;
  layout: PanelGraphLayout;
  canvasWidth: number;
  measureRef: Ref<HTMLElement>;
  onSelectLink: (link: PanelGraphLink) => void;
  onSelectNode: (id: string) => void;
  onHoverNode: (id: string | null) => void;
  onClear: () => void;
}) {
  const radial = layout.nodes[0]?.data.radial === true;
  // React Flow measures the avatar only. Labels extend up to 26px beyond it, and
  // v13 takes numeric padding in whole CSS pixels, not a fraction of the viewport.
  const fitOptions = {
    padding: radial || layout.density === "avatar" ? 32 : 12,
    minZoom: 0.15,
    maxZoom: 1.05,
  };
  return (
    <GraphCanvas
      label={label}
      nodes={layout.nodes}
      edges={layout.edges}
      nodeTypes={NODE_TYPES}
      edgeTypes={EDGE_TYPES}
      height={
        radial
          ? layout.height
          : Math.max(200, Math.min(layout.compact ? 360 : 280, layout.height + 16))
      }
      fitViewOptions={fitOptions}
      minZoom={0.15}
      maxZoom={1.5}
      canvasWidth={canvasWidth}
      measureRef={measureRef}
      dataSlot="panel-graph-canvas"
      onSelectNode={onSelectNode}
      onSelectEdge={id => {
        const link = layout.links.find(entry => entry.key === id);
        if (link) onSelectLink(link);
      }}
      onHoverNode={onHoverNode}
      onClear={onClear}
    />
  );
}

/**
 * `graph`: a read-only canvas of nodes and weighted edges (US-023 AC-3, AC-4). Over 16 nodes it
 * uses the compact layout; when names cannot fit it shows avatars only, with the name on hover.
 * The table alternative lists every edge with the same counts. Selecting a node or an edge sends
 * a `focus` event, so the program can filter other blocks to it.
 */
export function GraphBlock({ block }: { block: PanelBlock }) {
  const locale = useLocale();

  const graph = usePanelGraphBlock(block);
  const { feed, layout, nodes, selection } = graph;
  const partial =
    !!block.window && (block.window.first > 1 || block.window.last < block.window.total);

  if (layout.links.length === 0) {
    return (
      <div data-slot="panel-graph-block">
        <Empty
          icon={Network}
          size="compact"
          title={block.text || m.panels_no_links_yet({}, { locale })}
        />
      </div>
    );
  }

  return (
    <div
      className="flex min-w-0 flex-col gap-2"
      data-density={layout.density}
      data-slot="panel-graph-block"
      onKeyDown={graph.onKeyDown}
    >
      {graph.viewOwned ? null : (
        <GraphViewBar
          layout={layout}
          nodeCount={nodes.length}
          onViewChange={graph.setView}
          view={graph.view}
        />
      )}

      {graph.view === "table" ? (
        <GraphTable
          label={graph.label}
          links={layout.links}
          nodes={nodes}
          onSelect={graph.selectLink}
          selectedKey={selection.edgeKey}
        />
      ) : (
        <PanelCanvas
          key={`${layout.density}-${nodes.length}`}
          label={graph.label}
          layout={layout}
          measureRef={graph.measureRef}
          canvasWidth={graph.canvasWidth}
          onClear={graph.clear}
          onHoverNode={graph.hoverNode}
          onSelectLink={graph.selectLink}
          onSelectNode={graph.selectNode}
        />
      )}

      {feed ? (
        <GraphMessageSheet
          nodes={nodes}
          feed={feed}
          mentionCount={panelGraphSheetMentionCount(feed, layout.links)}
          partial={partial}
          onClose={graph.clear}
          onName={name => {
            if (selection.nodeId !== name && nodes.some(node => node.id === name)) {
              graph.selectNode(name);
            }
          }}
        />
      ) : null}
      {graph.viewOwned && graph.view === "graph" ? (
        <GraphRoutes
          partial={partial}
          links={layout.links}
          nodes={nodes}
          onSelect={graph.selectLink}
          selectedKey={selection.edgeKey}
        />
      ) : null}
      {feed ? null : (
        <SelectionLine
          paired={graph.viewOwned}
          links={layout.links}
          nodes={nodes}
          onOpenSession={graph.onOpenSession}
          selection={selection}
        />
      )}
    </div>
  );
}
