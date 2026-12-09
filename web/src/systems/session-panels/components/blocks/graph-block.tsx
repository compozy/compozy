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
} from "@compozy/ui";
import { Network } from "@compozy/ui/icons";
import {
  Background,
  BackgroundVariant,
  ReactFlow,
  type EdgeTypes,
  type NodeTypes,
} from "@xyflow/react";
import type { CSSProperties, Ref } from "react";

import { useThemePreference } from "@/systems/theme";

import { usePanelGraphBlock, type PanelGraphView } from "../../hooks/use-panel-graph-block";
import { formatGraphWeight } from "../../lib/panel-format";
import {
  panelGraphSheetMentionCount,
  type PanelGraphLayout,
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

function plural(count: number, one: string, many: string): string {
  return `${count} ${count === 1 ? one : many}`;
}

const VIEW_ITEMS: ReadonlyArray<{ value: PanelGraphView; label: string }> = [
  { value: "graph", label: "Graph" },
  { value: "table", label: "Table" },
];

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
  return (
    <div className="flex flex-wrap items-center justify-between gap-2">
      <PillGroup
        aria-label="Graph view"
        items={VIEW_ITEMS}
        onChange={onViewChange}
        size="sm"
        value={view}
      />
      <span className="text-micro text-subtle tabular-nums">
        {plural(nodeCount, "node", "nodes")} · {plural(layout.links.length, "link", "links")}
        {layout.compact ? " · Compact" : ""}
      </span>
    </div>
  );
}

function GraphCanvas({
  label,
  layout,
  nodeCount,
  measureRef,
  onSelectLink,
  onSelectNode,
  onHoverNode,
  onClear,
}: {
  label: string;
  layout: PanelGraphLayout;
  nodeCount: number;
  measureRef: Ref<HTMLElement>;
  onSelectLink: (link: PanelGraphLink) => void;
  onSelectNode: (id: string) => void;
  onHoverNode: (id: string | null) => void;
  onClear: () => void;
}) {
  const { resolvedTheme } = useThemePreference();
  const canvasHeight = Math.max(200, Math.min(layout.compact ? 360 : 280, layout.height + 16));
  return (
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
        key={`${layout.density}-${nodeCount}`}
        maxZoom={1.5}
        minZoom={0.4}
        nodeTypes={NODE_TYPES}
        nodes={layout.nodes}
        nodesConnectable={false}
        nodesDraggable={false}
        onEdgeClick={(_event, edge) => {
          const link = layout.links.find(entry => entry.key === edge.id);
          if (link) onSelectLink(link);
        }}
        onNodeClick={(_event, node) => onSelectNode(node.id)}
        onNodeMouseEnter={(_event, node) => onHoverNode(node.id)}
        onNodeMouseLeave={() => onHoverNode(null)}
        onPaneClick={onClear}
        proOptions={{ hideAttribution: true }}
      >
        <Background gap={22} size={1} variant={BackgroundVariant.Dots} />
      </ReactFlow>
    </figure>
  );
}

/**
 * `graph`: a read-only canvas of nodes and weighted edges (US-023 AC-3, AC-4). Over 16 nodes it
 * uses the compact layout; when names cannot fit it shows avatars only, with the name on hover.
 * The table alternative lists every edge with the same counts. Selecting a node or an edge sends
 * a `focus` event, so the program can filter other blocks to it.
 */
export function GraphBlock({ block }: { block: PanelBlock }) {
  const graph = usePanelGraphBlock(block);
  const { feed, layout, nodes, selection } = graph;

  if (layout.links.length === 0) {
    return (
      <div data-slot="panel-graph-block">
        <Empty icon={Network} size="compact" title={block.text || "No links yet."} />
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
        <GraphCanvas
          label={graph.label}
          layout={layout}
          measureRef={graph.measureRef}
          nodeCount={nodes.length}
          onClear={graph.clear}
          onHoverNode={graph.hoverNode}
          onSelectLink={graph.selectLink}
          onSelectNode={graph.selectNode}
        />
      )}

      {feed ? (
        <GraphMessageSheet
          feed={feed}
          mentionCount={panelGraphSheetMentionCount(feed, layout.links)}
          onClose={graph.clear}
          onName={name => {
            if (selection.nodeId !== name && nodes.some(node => node.id === name)) {
              graph.selectNode(name);
            }
          }}
        />
      ) : null}
      {feed || graph.viewOwned ? null : (
        <SelectionLine
          links={layout.links}
          nodes={nodes}
          onOpenSession={graph.onOpenSession}
          selection={selection}
        />
      )}
    </div>
  );
}
