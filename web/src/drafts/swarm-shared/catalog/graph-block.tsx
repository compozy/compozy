/**
 * `graph` block renderer (`_dx.md` §Block catalog (v1)).
 * Read-only top-to-bottom `@xyflow/react` + `@dagrejs/dagre` canvas using `FLOW_TOKEN_STYLE`
 * copied from `loop-editor-canvas.tsx:39-47` and `useCanvasTheme`. Sizes tightly to its laid-out
 * content with readable node titles at 440 px and switches between small, compact (>16 nodes),
 * and the accessible `@compozy/ui` `Table` alternative.
 */
import "@xyflow/react/dist/style.css";

import { AlertCircle } from "@compozy/ui/icons";
import {
  Background,
  BackgroundVariant,
  ReactFlow,
  type EdgeTypes,
  type NodeTypes,
} from "@xyflow/react";
import { useState, type CSSProperties } from "react";

import {
  Pill,
  PillGroup,
  Skeleton,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@compozy/ui";

import { useCanvasTheme } from "../../always-on-agents-shared/use-canvas-theme";
import type { CatalogGraphEdge, CatalogGraphNode } from "./catalog-types";
import { CatalogGraphEdgeView, CatalogGraphNodeView } from "./graph-elements";
import { layoutCatalogGraph } from "./graph-layout";

const FLOW_TOKEN_STYLE = {
  "--xy-background-color-default": "var(--color-canvas)",
  "--xy-edge-stroke-default": "color-mix(in srgb, var(--color-fg) 20%, var(--color-canvas))",
  "--xy-edge-stroke-width-default": "1.5",
  "--xy-handle-background-color-default":
    "color-mix(in srgb, var(--color-fg) 24%, var(--color-canvas))",
  "--xy-handle-border-color-default": "var(--color-line)",
} as CSSProperties;

const NODE_TYPES: NodeTypes = { catalogNode: CatalogGraphNodeView };
const EDGE_TYPES: EdgeTypes = { catalogEdge: CatalogGraphEdgeView };

export type GraphViewMode = "small" | "compact" | "table";

export interface GraphBlockProps {
  nodes: readonly CatalogGraphNode[];
  edges: readonly CatalogGraphEdge[];
  compactNodes?: readonly CatalogGraphNode[];
  compactEdges?: readonly CatalogGraphEdge[];
  tableLabel: string;
  initialMode?: GraphViewMode;
  loading?: boolean;
  error?: string;
}

interface GraphSelection {
  nodeId: string | null;
  edgeId: string | null;
}

const NO_SELECTION: GraphSelection = { nodeId: null, edgeId: null };

function edgeDetail(edge: CatalogGraphEdge): string {
  return edge.label ?? `${edge.weight} links`;
}

function GraphLoadingState() {
  return (
    <div aria-busy="true" className="flex flex-col gap-2.5" data-slot="catalog-graph-block">
      <Skeleton className="h-7 w-52 rounded-md" />
      <Skeleton className="h-64 w-full rounded-lg" />
    </div>
  );
}

function GraphErrorState({ error }: { error: string }) {
  return (
    <div
      className="flex items-center gap-2 border-b border-line py-2.5 text-meta text-destructive"
      data-slot="catalog-graph-block"
      role="alert"
    >
      <AlertCircle aria-hidden="true" className="size-4 shrink-0" />
      <span>{error}</span>
    </div>
  );
}

function GraphEdgeTable({
  edges,
  label,
  nodeTitle,
}: {
  edges: readonly CatalogGraphEdge[];
  label: string;
  nodeTitle: (id: string) => string;
}) {
  return (
    <div className="overflow-x-auto rounded-lg border border-line">
      <Table aria-label={label}>
        <TableHeader>
          <TableRow>
            <TableHead>From</TableHead>
            <TableHead>To</TableHead>
            <TableHead className="text-right">Weight</TableHead>
            <TableHead>Details</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {edges.map(edge => (
            <TableRow key={edge.id}>
              <TableCell className="font-medium text-fg-strong">{nodeTitle(edge.from)}</TableCell>
              <TableCell className="text-fg">{nodeTitle(edge.to)}</TableCell>
              <TableCell className="text-right tabular-nums">{edge.weight}</TableCell>
              <TableCell className="text-muted-foreground">{edgeDetail(edge)}</TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </div>
  );
}

function SelectedEdgeDetail({
  edge,
  nodeTitle,
}: {
  edge: CatalogGraphEdge;
  nodeTitle: (id: string) => string;
}) {
  const notes = edge.notes ?? [];
  return (
    <div className="flex flex-col gap-1 border-t border-line-soft pt-2 text-meta">
      <div className="flex items-center justify-between gap-2">
        <span className="font-medium text-fg-strong">
          {nodeTitle(edge.from)} → {nodeTitle(edge.to)}
        </span>
        <span className="text-micro text-subtle tabular-nums">{edgeDetail(edge)}</span>
      </div>
      {notes.length > 0 ? (
        <div className="flex flex-wrap gap-1.5">
          {notes.map(note => (
            <Pill key={note} size="xs" tone="neutral">
              {note}
            </Pill>
          ))}
        </div>
      ) : null}
    </div>
  );
}

function GraphCanvas({
  layout,
  flowKey,
  onSelectionChange,
  onHoverNode,
}: {
  layout: ReturnType<typeof layoutCatalogGraph>;
  flowKey: string;
  onSelectionChange: (update: (prev: GraphSelection) => GraphSelection) => void;
  onHoverNode: (nodeId: string | null) => void;
}) {
  const theme = useCanvasTheme();
  const { flowNodes, flowEdges, compact, contentHeight } = layout;
  const canvasHeight = Math.max(195, Math.min(262, contentHeight + 14));
  return (
    <div
      className="relative w-full overflow-hidden rounded-lg border border-line bg-canvas"
      style={{ ...FLOW_TOKEN_STYLE, height: canvasHeight }}
    >
      <ReactFlow
        forceColorMode={theme}
        edgeTypes={EDGE_TYPES}
        edges={flowEdges}
        elementsSelectable
        fitView
        fitViewOptions={{
          padding: 0.08,
          minZoom: compact ? 0.58 : 0.85,
          maxZoom: 1.05,
        }}
        key={flowKey}
        maxZoom={1.5}
        minZoom={compact ? 0.5 : 0.7}
        nodeTypes={NODE_TYPES}
        nodes={flowNodes}
        nodesConnectable={false}
        nodesDraggable={false}
        onEdgeClick={(_event, edge) =>
          onSelectionChange(prev => ({
            nodeId: null,
            edgeId: prev.edgeId === edge.id ? null : edge.id,
          }))
        }
        onNodeClick={(_event, node) =>
          onSelectionChange(prev => ({
            edgeId: null,
            nodeId: prev.nodeId === node.id ? null : node.id,
          }))
        }
        onNodeMouseEnter={(_event, node) => onHoverNode(node.id)}
        onNodeMouseLeave={() => onHoverNode(null)}
        onPaneClick={() => onSelectionChange(() => NO_SELECTION)}
        proOptions={{ hideAttribution: true }}
      >
        <Background gap={22} size={1} variant={BackgroundVariant.Dots} />
      </ReactFlow>
    </div>
  );
}

/** Mode switch, laid-out canvas or table, and the selected link detail. */
function GraphView({
  nodes,
  edges,
  compactNodes,
  compactEdges,
  tableLabel,
  initialMode = "small",
}: Omit<GraphBlockProps, "loading" | "error">) {
  const [mode, setMode] = useState<GraphViewMode>(initialMode);
  const [selection, setSelection] = useState<GraphSelection>({
    nodeId: null,
    edgeId: edges[2]?.id ?? null,
  });
  const [hoveredNodeId, setHoveredNodeId] = useState<string | null>(null);

  const compactMode = mode === "compact";
  const activeNodes = (compactMode ? compactNodes : undefined) ?? nodes;
  const activeEdges = (compactMode ? compactEdges : undefined) ?? edges;
  const layout = layoutCatalogGraph(activeNodes, activeEdges, {
    selectedNodeId: selection.nodeId,
    hoveredNodeId,
    selectedEdgeId: selection.edgeId,
  });

  const nodeTitle = (id: string) => activeNodes.find(n => n.id === id)?.title ?? id;
  const selectedEdge = activeEdges.find(e => e.id === selection.edgeId);
  const isTable = mode === "table";

  const modeItems = [
    { value: "small" as const, label: `Graph (${nodes.length})` },
    ...(compactNodes
      ? [{ value: "compact" as const, label: `Compact (${compactNodes.length})` }]
      : []),
    { value: "table" as const, label: "Table" },
  ];

  return (
    <div className="flex min-w-0 flex-col gap-2" data-slot="catalog-graph-block">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <PillGroup
          aria-label="Graph view mode"
          items={modeItems}
          onChange={next => {
            setMode(next);
            setSelection(NO_SELECTION);
          }}
          size="sm"
          value={mode}
        />
        {layout.compact && !isTable ? (
          <Pill size="xs" tone="neutral">
            Compact mode (&gt;16 nodes)
          </Pill>
        ) : (
          <span className="text-micro text-subtle tabular-nums">
            {activeNodes.length} nodes · {activeEdges.length} links
          </span>
        )}
      </div>

      {isTable ? (
        <GraphEdgeTable edges={activeEdges} label={tableLabel} nodeTitle={nodeTitle} />
      ) : (
        <GraphCanvas
          flowKey={`${mode}-${activeNodes.length}`}
          layout={layout}
          onHoverNode={setHoveredNodeId}
          onSelectionChange={setSelection}
        />
      )}

      {!isTable && selectedEdge ? (
        <SelectedEdgeDetail edge={selectedEdge} nodeTitle={nodeTitle} />
      ) : null}
    </div>
  );
}

export function GraphBlock({ loading = false, error, ...props }: GraphBlockProps) {
  if (loading) return <GraphLoadingState />;
  if (error) return <GraphErrorState error={error} />;
  return <GraphView {...props} />;
}
