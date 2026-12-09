import "@xyflow/react/style.css";

import {
  Button,
  Empty,
  PillGroup,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
  useMeasure,
} from "@compozy/ui";
import { Network } from "@compozy/ui/icons";
import {
  Background,
  BackgroundVariant,
  ReactFlow,
  type EdgeTypes,
  type NodeTypes,
} from "@xyflow/react";
import { use, useState, type CSSProperties } from "react";

import { useThemePreference } from "@/systems/theme";

import { PanelGraphViewContext } from "../../contexts/panel-block-context";
import { usePanelBlockHost } from "../../hooks/use-panel-block-host";
import { usePanelGraphSelection } from "../../hooks/use-panel-graph-selection";
import { formatGraphWeight } from "../../lib/panel-format";
import {
  layoutPanelGraph,
  panelGraphDensity,
  panelGraphLinkKey,
  placePanelGraph,
  type PanelGraphLink,
  type PanelGraphSelection,
} from "../../lib/panel-graph-layout";
import type { PanelBlock, PanelNode } from "../../types";
import { PanelGraphEdgeView, PanelGraphNodeView } from "./graph-elements";
import { GraphMessageSheet } from "./graph-message-sheet";

// The Loop editor's token mapping, so both read-only canvases share one look.
const FLOW_TOKEN_STYLE = {
  "--xy-background-color-default": "var(--color-canvas)",
  "--xy-edge-stroke-default": "color-mix(in srgb, var(--color-fg) 20%, var(--color-canvas))",
  "--xy-edge-stroke-width-default": "1.5",
  "--xy-handle-background-color-default":
    "color-mix(in srgb, var(--color-fg) 24%, var(--color-canvas))",
  "--xy-handle-border-color-default": "var(--color-line)",
} as CSSProperties;

const NODE_TYPES: NodeTypes = { panelNode: PanelGraphNodeView };
const EDGE_TYPES: EdgeTypes = { panelEdge: PanelGraphEdgeView };

type GraphView = "graph" | "table";

function sheetSelection(feed: PanelBlock | undefined): PanelGraphSelection | undefined {
  const [from, to] = feed?.spans?.filter(span => span.type === "mention") ?? [];
  if (!from?.name) return undefined;
  return {
    edgeKey: to?.name ? panelGraphLinkKey(from.name, to.name) : null,
    nodeId: to?.name ? null : from.name,
    hoveredNodeId: null,
  };
}

function sheetMentionCount(feed: PanelBlock, links: readonly PanelGraphLink[]) {
  const selection = sheetSelection(feed);
  if (!selection) return 0;
  const { nodeId, edgeKey } = selection;
  if (edgeKey) return links.find(link => link.key === edgeKey)?.weight ?? 0;
  return links.reduce(
    (count, link) => count + (link.from === nodeId || link.to === nodeId ? link.weight : 0),
    0
  );
}

function nodeTitle(nodes: readonly PanelNode[], id: string): string {
  return nodes.find(node => node.id === id)?.title ?? id;
}

function GraphTable({
  label,
  nodes,
  links,
  selectedKey,
  onSelect,
}: {
  label: string;
  nodes: readonly PanelNode[];
  links: readonly PanelGraphLink[];
  selectedKey: string | null;
  onSelect: (link: PanelGraphLink) => void;
}) {
  return (
    <div className="overflow-x-auto rounded-md border border-line" data-slot="panel-graph-table">
      <Table aria-label={label}>
        <TableHeader>
          <TableRow>
            <TableHead>From</TableHead>
            <TableHead>To</TableHead>
            <TableHead className="text-right">Count</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {links.map(link => (
            <TableRow
              data-graph-link={link.key}
              data-state={selectedKey === link.key ? "selected" : undefined}
              key={link.key}
            >
              <TableCell className="font-medium text-fg-strong">
                <button
                  aria-pressed={selectedKey === link.key}
                  className="rounded-xs text-left outline-none hover:underline focus-visible:shadow-focus-ring"
                  onClick={() => onSelect(link)}
                  type="button"
                >
                  {nodeTitle(nodes, link.from)}
                </button>
              </TableCell>
              <TableCell className="text-fg">{nodeTitle(nodes, link.to)}</TableCell>
              <TableCell className="text-right tabular-nums">
                {formatGraphWeight(link.weight)}
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </div>
  );
}

function SelectionLine({
  nodes,
  selection,
  links,
  onOpenSession,
}: {
  nodes: readonly PanelNode[];
  selection: PanelGraphSelection;
  links: readonly PanelGraphLink[];
  onOpenSession?: (sessionId: string) => void;
}) {
  const link = links.find(entry => entry.key === selection.edgeKey);
  const node = nodes.find(entry => entry.id === selection.nodeId);
  if (!link && !node) return null;
  const sessionId = node?.session_id;
  return (
    <div
      className="flex items-center justify-between gap-2 border-t border-line-soft pt-2 text-meta"
      role="status"
    >
      <span className="min-w-0 truncate font-medium text-fg-strong">
        {link ? `${nodeTitle(nodes, link.from)} → ${nodeTitle(nodes, link.to)}` : node?.title}
      </span>
      {link ? (
        <span className="shrink-0 text-micro text-subtle tabular-nums">
          {formatGraphWeight(link.weight)}
        </span>
      ) : sessionId && onOpenSession ? (
        <Button onClick={() => onOpenSession(sessionId)} size="xs" type="button" variant="quiet">
          Open session
        </Button>
      ) : null}
    </div>
  );
}

/**
 * `graph`: a read-only canvas of nodes and weighted edges (US-023 AC-3, AC-4). Over 16 nodes it
 * uses the compact layout; when names cannot fit it shows avatars only, with the name on hover.
 * The table alternative lists every edge with the same counts. Selecting a node or an edge sends
 * a `focus` event, so the program can filter other blocks to it.
 */
export function GraphBlock({ block }: { block: PanelBlock }) {
  const { sendEvent, onOpenSession } = usePanelBlockHost();
  const graphView = use(PanelGraphViewContext);
  const { resolvedTheme } = useThemePreference();
  const [measureRef, bounds] = useMeasure<HTMLElement>();
  const [localView, setView] = useState<GraphView>("graph");
  const view = graphView ?? localView;
  const feed = block.blocks?.find(child => child.type === "feed");
  const { selection, clear, selectLink, selectNode, hoverNode, onKeyDown } = usePanelGraphSelection(
    block.id,
    sendEvent,
    sheetSelection(feed)
  );
  const nodes = block.nodes ?? [];
  const edges = block.edges ?? [];
  const density = panelGraphDensity(nodes, edges, bounds.width);
  // Places depend on the data and the width only; hover and selection only restyle them.
  const placement = placePanelGraph(nodes, edges, density);
  const layout = layoutPanelGraph(nodes, placement, selection);
  const label = block.table_label?.trim() || "Links between nodes";

  if (layout.links.length === 0) {
    return (
      <div data-slot="panel-graph-block">
        <Empty icon={Network} size="compact" title={block.text || "No links yet."} />
      </div>
    );
  }

  const canvasHeight = Math.max(200, Math.min(layout.compact ? 360 : 280, layout.height + 16));
  return (
    <div
      className="flex min-w-0 flex-col gap-2"
      data-density={layout.density}
      data-slot="panel-graph-block"
      onKeyDown={onKeyDown}
    >
      {graphView ? null : (
        <div className="flex flex-wrap items-center justify-between gap-2">
          <PillGroup
            aria-label="Graph view"
            items={[
              { value: "graph" as const, label: "Graph" },
              { value: "table" as const, label: "Table" },
            ]}
            onChange={setView}
            size="sm"
            value={view}
          />
          <span className="text-micro text-subtle tabular-nums">
            {nodes.length} {nodes.length === 1 ? "node" : "nodes"} · {layout.links.length}{" "}
            {layout.links.length === 1 ? "link" : "links"}
            {layout.compact ? " · Compact" : ""}
          </span>
        </div>
      )}

      {view === "table" ? (
        <GraphTable
          label={label}
          links={layout.links}
          nodes={nodes}
          onSelect={selectLink}
          selectedKey={selection.edgeKey}
        />
      ) : (
        <figure
          aria-label={label}
          className="relative w-full overflow-hidden rounded-md border border-line bg-canvas"
          data-slot="panel-graph-canvas"
          ref={measureRef}
          style={{ ...FLOW_TOKEN_STYLE, height: canvasHeight }}
        >
          <ReactFlow
            edgeTypes={EDGE_TYPES}
            edges={layout.edges}
            edgesReconnectable={false}
            elementsSelectable
            fitView
            fitViewOptions={{ padding: 0.08, minZoom: layout.compact ? 0.45 : 0.7, maxZoom: 1.05 }}
            forceColorMode={resolvedTheme}
            key={`${layout.density}-${nodes.length}`}
            maxZoom={1.5}
            minZoom={0.4}
            nodeTypes={NODE_TYPES}
            nodes={layout.nodes}
            nodesConnectable={false}
            nodesDraggable={false}
            onEdgeClick={(_event, edge) => {
              const link = layout.links.find(entry => entry.key === edge.id);
              if (link) selectLink(link);
            }}
            onNodeClick={(_event, node) => selectNode(node.id)}
            onNodeMouseEnter={(_event, node) => hoverNode(node.id)}
            onNodeMouseLeave={() => hoverNode(null)}
            onPaneClick={clear}
            proOptions={{ hideAttribution: true }}
          >
            <Background gap={22} size={1} variant={BackgroundVariant.Dots} />
          </ReactFlow>
        </figure>
      )}

      {feed ? (
        <GraphMessageSheet
          feed={feed}
          mentionCount={sheetMentionCount(feed, layout.links)}
          onClose={clear}
          onName={name => {
            if (selection.nodeId !== name && nodes.some(node => node.id === name)) selectNode(name);
          }}
        />
      ) : graphView ? null : (
        <SelectionLine
          links={layout.links}
          nodes={nodes}
          onOpenSession={onOpenSession}
          selection={selection}
        />
      )}
    </div>
  );
}
