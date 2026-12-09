/**
 * Custom read-only `@xyflow/react` node and edge renderers for `GraphBlock`.
 * Top-to-bottom handles for narrow panels; neutral rounded-square nodes with `AgentAvatar`
 * and `StateGlyph`; compact mode keeps the avatar and drops the subtitle.
 */
import {
  BaseEdge,
  EdgeLabelRenderer,
  getSmoothStepPath,
  Handle,
  Position,
  type EdgeProps,
  type NodeProps,
} from "@xyflow/react";

import { StateGlyph, cn } from "@compozy/ui";

import { AgentAvatar } from "../../always-on-agents-shared/agent-avatar";
import type { GraphEdgeData, GraphNodeData } from "./graph-layout";

function stateGlyphFor(
  state: GraphNodeData["node"]["state"]
): "running" | "idle" | "attention" | "failed" | "done" {
  return state ?? "idle";
}

export function CatalogGraphNodeView({ data }: NodeProps) {
  const { node, compact, dimmed, selected } = data as GraphNodeData;
  const glyph = stateGlyphFor(node.state);

  return (
    <div
      className={cn(
        "relative flex items-center gap-2 rounded-md border transition-colors duration-fast ease-out",
        compact ? "h-7 w-[116px] px-2" : "h-[40px] w-[166px] px-2",
        selected
          ? "border-line-focus bg-canvas-soft text-fg ring-1 ring-line-focus"
          : dimmed
            ? "border-line bg-canvas text-muted-foreground hover:border-line-strong"
            : "border-line-strong bg-canvas-soft text-fg hover:border-line-focus"
      )}
      data-dimmed={dimmed ? "true" : undefined}
      data-graph-node={node.id}
    >
      <Handle
        className="!size-1.5 !border-line !bg-indicator"
        isConnectable={false}
        position={Position.Top}
        type="target"
      />
      <span className={cn("shrink-0", dimmed && "opacity-75")}>
        <AgentAvatar
          appearance={{ avatar: "generated", seed: node.title }}
          label={node.title}
          quietIdle
          size={compact ? 18 : 20}
          still
        />
      </span>
      <div className="flex min-w-0 flex-1 flex-col">
        <span
          className={cn(
            "truncate font-medium",
            compact ? "text-micro" : "text-meta",
            dimmed ? "text-muted-foreground" : "text-fg-strong"
          )}
          title={node.title}
        >
          {node.title}
        </span>
        {!compact && node.subtitle ? (
          <span
            className={cn(
              "truncate text-micro",
              dimmed ? "text-subtle" : "text-muted-foreground"
            )}
          >
            {node.subtitle}
          </span>
        ) : null}
      </div>
      <StateGlyph size="sm" state={glyph} still={glyph !== "running"} />
      <Handle
        className="!size-1.5 !border-line !bg-indicator"
        isConnectable={false}
        position={Position.Bottom}
        type="source"
      />
    </div>
  );
}

export function CatalogGraphEdgeView({
  id,
  sourceX,
  sourceY,
  targetX,
  targetY,
  sourcePosition,
  targetPosition,
  data,
}: EdgeProps) {
  const edgeData = data as GraphEdgeData | undefined;
  const weight = edgeData?.edge.weight ?? 1;
  const dimmed = Boolean(edgeData?.dimmed);
  const selected = Boolean(edgeData?.selected);

  const [edgePath, labelX, labelY] = getSmoothStepPath({
    sourceX,
    sourceY,
    targetX,
    targetY,
    sourcePosition,
    targetPosition,
    borderRadius: 8,
  });

  const strokeWidth = selected
    ? Math.min(2.8, 1.4 + weight * 0.35)
    : dimmed
      ? 1.25
      : Math.min(2.6, 1.2 + weight * 0.35);

  return (
    <>
      <BaseEdge
        id={id}
        path={edgePath}
        style={{
          stroke: selected
            ? "var(--color-fg-strong)"
            : dimmed
              ? "var(--color-line)"
              : "var(--color-line-strong)",
          strokeWidth,
        }}
      />
      {weight > 1 || selected ? (
        <EdgeLabelRenderer>
          <div
            className={cn(
              "nodrag nopan pointer-events-none absolute -translate-x-1/2 -translate-y-1/2 rounded-pill border px-1.5 py-0.5 text-micro tabular-nums",
              selected
                ? "border-line-strong bg-canvas font-medium text-fg-strong"
                : dimmed
                  ? "border-line bg-canvas text-muted-foreground"
                  : "border-line-strong bg-canvas text-fg"
            )}
            style={{ transform: `translate(${labelX}px, ${labelY}px)` }}
          >
            {weight}
          </div>
        </EdgeLabelRenderer>
      ) : null}
    </>
  );
}
