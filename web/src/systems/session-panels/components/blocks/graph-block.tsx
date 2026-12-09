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
import { useState, type CSSProperties, type KeyboardEvent } from "react";

import { useThemePreference } from "@/systems/theme";

import { PANEL_FOCUS_HANDLER, panelFocusArgs, type PanelFocusTarget } from "../../lib/panel-events";
import {
  layoutPanelGraph,
  panelGraphDensity,
  placePanelGraph,
  type PanelGraphLink,
  type PanelGraphSelection,
} from "../../lib/panel-graph-layout";
import type { PanelBlock, PanelNode } from "../../types";
import { formatGraphWeight, PanelGraphEdgeView, PanelGraphNodeView } from "./graph-elements";
import { usePanelBlockHost } from "./panel-block-context";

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

const NO_SELECTION: PanelGraphSelection = { nodeId: null, edgeKey: null, hoveredNodeId: null };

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
  const { resolvedTheme } = useThemePreference();
  const [measureRef, bounds] = useMeasure<HTMLDivElement>();
  const [view, setView] = useState<GraphView>("graph");
  const [selection, setSelection] = useState<PanelGraphSelection>(NO_SELECTION);
  const nodes = block.nodes ?? [];
  const edges = block.edges ?? [];
  const density = panelGraphDensity(nodes, edges, bounds.width);
  // Places depend on the data and the width only; hover and selection only restyle them.
  const placement = placePanelGraph(nodes, edges, density);
  const layout = layoutPanelGraph(nodes, placement, selection);
  const label = block.table_label?.trim() || "Links between nodes";

  const focus = (next: PanelGraphSelection, target: PanelFocusTarget) => {
    setSelection(next);
    sendEvent?.(PANEL_FOCUS_HANDLER, panelFocusArgs(block.id, target));
  };
  const clear = () => {
    if (selection.nodeId || selection.edgeKey) focus(NO_SELECTION, null);
  };
  const selectLink = (link: PanelGraphLink) => {
    if (selection.edgeKey === link.key) clear();
    else focus({ ...NO_SELECTION, edgeKey: link.key }, { edge: { from: link.from, to: link.to } });
  };
  const selectNode = (id: string) => {
    if (selection.nodeId === id) clear();
    else focus({ ...NO_SELECTION, nodeId: id }, { node: id });
  };
  const onKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
    if (event.key !== "Escape" || (!selection.nodeId && !selection.edgeKey)) return;
    event.stopPropagation();
    clear();
  };

  if (layout.links.length === 0) {
    return (
      <div data-slot="panel-graph-block">
        <Empty icon={Network} size="compact" title="No links yet." />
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

      {view === "table" ? (
        <GraphTable
          label={label}
          links={layout.links}
          nodes={nodes}
          onSelect={selectLink}
          selectedKey={selection.edgeKey}
        />
      ) : (
        <div
          aria-label={label}
          className="relative w-full overflow-hidden rounded-md border border-line bg-canvas"
          data-slot="panel-graph-canvas"
          ref={measureRef}
          role="figure"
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
            onNodeMouseEnter={(_event, node) =>
              setSelection(prev => ({ ...prev, hoveredNodeId: node.id }))
            }
            onNodeMouseLeave={() => setSelection(prev => ({ ...prev, hoveredNodeId: null }))}
            onPaneClick={clear}
            proOptions={{ hideAttribution: true }}
          >
            <Background gap={22} size={1} variant={BackgroundVariant.Dots} />
          </ReactFlow>
        </div>
      )}

      <SelectionLine
        links={layout.links}
        nodes={nodes}
        onOpenSession={onOpenSession}
        selection={selection}
      />
    </div>
  );
}
