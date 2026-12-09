/**
 * `graph` block renderer (`_dx.md` §Block catalog (v1)).
 * Read-only top-to-bottom `@xyflow/react` + `@dagrejs/dagre` canvas using `FLOW_TOKEN_STYLE`
 * copied from `loop-editor-canvas.tsx:39-47` and `useCanvasTheme`. Sizes tightly to its laid-out
 * content with readable node titles at 440 px and switches between small, compact (>16 nodes),
 * and the accessible `@compozy/ui` `Table` alternative.
 */
import "@xyflow/react/dist/style.css";

import { AlertCircle } from "@compozy/ui/icons";
import { Background, BackgroundVariant, ReactFlow, type EdgeTypes, type NodeTypes } from "@xyflow/react";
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

export function GraphBlock({
  nodes,
  edges,
  compactNodes,
  compactEdges,
  tableLabel,
  initialMode = "small",
  loading = false,
  error,
}: GraphBlockProps) {
  const theme = useCanvasTheme();
  const [mode, setMode] = useState<GraphViewMode>(initialMode);
  const [selection, setSelection] = useState<{ nodeId: string | null; edgeId: string | null }>({
    nodeId: null,
    edgeId: edges[2]?.id ?? null,
  });
  const [hoveredNodeId, setHoveredNodeId] = useState<string | null>(null);

  if (loading) {
    return (
      <div aria-busy="true" className="flex flex-col gap-2.5" data-slot="catalog-graph-block">
        <Skeleton className="h-7 w-52 rounded-md" />
        <Skeleton className="h-64 w-full rounded-lg" />
      </div>
    );
  }

  if (error) {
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

  const activeNodes = mode === "compact" && compactNodes ? compactNodes : nodes;
  const activeEdges = mode === "compact" && compactEdges ? compactEdges : edges;
  const { flowNodes, flowEdges, compact, contentHeight } = layoutCatalogGraph(
    activeNodes,
    activeEdges,
    {
      selectedNodeId: selection.nodeId,
      hoveredNodeId,
      selectedEdgeId: selection.edgeId,
    }
  );

  const canvasHeight = Math.max(195, Math.min(262, contentHeight + 14));
  const nodeTitle = (id: string) => activeNodes.find(n => n.id === id)?.title ?? id;
  const selectedEdge = selection.edgeId
    ? activeEdges.find(e => e.id === selection.edgeId) ?? null
    : null;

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
            setSelection({ nodeId: null, edgeId: null });
          }}
          size="sm"
          value={mode}
        />
        {compact && mode !== "table" ? (
          <Pill size="xs" tone="neutral">
            Compact mode (&gt;16 nodes)
          </Pill>
        ) : (
          <span className="text-micro text-subtle tabular-nums">
            {activeNodes.length} nodes · {activeEdges.length} links
          </span>
        )}
      </div>

      {mode === "table" ? (
        <div className="overflow-x-auto rounded-lg border border-line">
          <Table aria-label={tableLabel}>
            <TableHeader>
              <TableRow>
                <TableHead>From</TableHead>
                <TableHead>To</TableHead>
                <TableHead className="text-right">Weight</TableHead>
                <TableHead>Details</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {activeEdges.map(edge => (
                <TableRow key={edge.id}>
                  <TableCell className="font-medium text-fg-strong">
                    {nodeTitle(edge.from)}
                  </TableCell>
                  <TableCell className="text-fg">{nodeTitle(edge.to)}</TableCell>
                  <TableCell className="text-right tabular-nums">{edge.weight}</TableCell>
                  <TableCell className="text-muted-foreground">
                    {edge.label ?? `${edge.weight} links`}
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </div>
      ) : (
        <div
          className="relative w-full overflow-hidden rounded-lg border border-line bg-canvas"
          style={{ ...FLOW_TOKEN_STYLE, height: canvasHeight }}
        >
          <ReactFlow
            colorMode={theme}
            edgeTypes={EDGE_TYPES}
            edges={flowEdges}
            elementsSelectable
            fitView
            fitViewOptions={{
              padding: 0.08,
              minZoom: compact ? 0.58 : 0.85,
              maxZoom: 1.05,
            }}
            key={`${mode}-${activeNodes.length}`}
            maxZoom={1.5}
            minZoom={compact ? 0.5 : 0.7}
            nodeTypes={NODE_TYPES}
            nodes={flowNodes}
            nodesConnectable={false}
            nodesDraggable={false}
            onEdgeClick={(_event, edge) =>
              setSelection(prev => ({
                nodeId: null,
                edgeId: prev.edgeId === edge.id ? null : edge.id,
              }))
            }
            onNodeClick={(_event, node) =>
              setSelection(prev => ({
                edgeId: null,
                nodeId: prev.nodeId === node.id ? null : node.id,
              }))
            }
            onNodeMouseEnter={(_event, node) => setHoveredNodeId(node.id)}
            onNodeMouseLeave={() => setHoveredNodeId(null)}
            onPaneClick={() => setSelection({ nodeId: null, edgeId: null })}
            proOptions={{ hideAttribution: true }}
          >
            <Background gap={22} size={1} variant={BackgroundVariant.Dots} />
          </ReactFlow>
        </div>
      )}

      {mode !== "table" && selectedEdge ? (
        <div className="flex flex-col gap-1 border-t border-line-soft pt-2 text-meta">
          <div className="flex items-center justify-between gap-2">
            <span className="font-medium text-fg-strong">
              {nodeTitle(selectedEdge.from)} → {nodeTitle(selectedEdge.to)}
            </span>
            <span className="text-micro text-subtle tabular-nums">
              {selectedEdge.label ?? `${selectedEdge.weight} links`}
            </span>
          </div>
          {selectedEdge.notes && selectedEdge.notes.length > 0 ? (
            <div className="flex flex-wrap gap-1.5">
              {selectedEdge.notes.map(note => (
                <Pill key={note} size="xs" tone="neutral">
                  {note}
                </Pill>
              ))}
            </div>
          ) : null}
        </div>
      ) : null}
    </div>
  );
}
