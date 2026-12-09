/**
 * Custom XYFlow separated bidirectional edge with directional chevron, viewport fitter, and
 * top-right zoom controls. The node lives in `mention-graph-node.tsx`. Dimmed edges lower
 * contrast via muted border tokens (never low opacity) so they stay legible in both themes.
 */
import { Maximize, ZoomIn, ZoomOut } from "@compozy/ui/icons";
import {
  BaseEdge,
  EdgeLabelRenderer,
  Panel,
  getBezierPath,
  useNodesInitialized,
  useReactFlow,
  type EdgeProps,
} from "@xyflow/react";
import { useEffect } from "react";

import { Button, cn } from "@compozy/ui";

import type { GraphViewport, MentionFlowEdge } from "./graph-model";

const EDGE_INTERACTION_WIDTH = 28;
const PAIR_ENDPOINT_OFFSET_PX = 11;
const PAIR_CURVE_BOW_PX = 20;

/**
 * Separates opposing edges between a pair onto opposite sides of their canonical top->bottom axis
 * (`side = -1` left for downward, `side = +1` right for upward) and returns a tiny directional
 * arrow chevron near the target end so both counts and directions read cleanly.
 */
function buildSeparatedEdgePath({
  sourceX,
  sourceY,
  targetX,
  targetY,
  side,
}: {
  sourceX: number;
  sourceY: number;
  targetX: number;
  targetY: number;
  side: -1 | 1;
}): { path: string; arrowPath: string; labelX: number; labelY: number } {
  const sx = sourceX + side * PAIR_ENDPOINT_OFFSET_PX;
  const sy = sourceY;
  const tx = targetX + side * PAIR_ENDPOINT_OFFSET_PX;
  const ty = targetY;

  const downX = sy <= ty ? tx - sx : sx - tx;
  const downY = sy <= ty ? ty - sy : sy - ty;
  const len = Math.hypot(downX, downY) || 1;
  // Right-hand perpendicular of the top->bottom vector (perpX > 0 points right).
  const perpX = downY / len;
  const perpY = -downX / len;

  const cx = (sx + tx) / 2 + perpX * PAIR_CURVE_BOW_PX * side;
  const cy = (sy + ty) / 2 + perpY * PAIR_CURVE_BOW_PX * side;
  const path = `M ${sx.toFixed(1)} ${sy.toFixed(1)} Q ${cx.toFixed(1)} ${cy.toFixed(1)} ${tx.toFixed(1)} ${ty.toFixed(1)}`;
  const labelX = 0.25 * sx + 0.5 * cx + 0.25 * tx;
  const labelY = 0.25 * sy + 0.5 * cy + 0.25 * ty;

  const t = 0.84;
  const inv = 1 - t;
  const ax = inv * inv * sx + 2 * inv * t * cx + t * t * tx;
  const ay = inv * inv * sy + 2 * inv * t * cy + t * t * ty;
  const dtx = 2 * inv * (cx - sx) + 2 * t * (tx - cx);
  const dty = 2 * inv * (cy - sy) + 2 * t * (ty - cy);
  const tLen = Math.hypot(dtx, dty) || 1;
  const ux = dtx / tLen;
  const uy = dty / tLen;
  const back = 5.5;
  const wing = 3.2;
  const x1 = ax - ux * back - uy * wing;
  const y1 = ay - uy * back + ux * wing;
  const x2 = ax - ux * back + uy * wing;
  const y2 = ay - uy * back - ux * wing;
  const arrowPath = `M ${x1.toFixed(1)} ${y1.toFixed(1)} L ${ax.toFixed(1)} ${ay.toFixed(1)} L ${x2.toFixed(1)} ${y2.toFixed(1)}`;

  return { path, arrowPath, labelX, labelY };
}

function edgeChipClass(isSelected: boolean, dimmed: boolean): string {
  if (isSelected) return "border-line-strong bg-primary text-primary-foreground shadow-card";
  if (dimmed) return "border-line-soft bg-canvas text-subtle";
  return "border-line bg-elevated text-fg-2 shadow-card";
}

/** Weight, emphasis, and stroke for one edge from its data and XYFlow selection. */
function edgeVisuals(data: MentionFlowEdge["data"], selected: boolean | undefined) {
  const weight = data?.weight ?? 1;
  const isSelected = Boolean(selected || data?.selected);
  const dimmed = Boolean(data?.dimmed);
  const baseWidth = Math.min(3.2, 1.15 + weight * 0.36);
  let strokeWidth = baseWidth;
  // Muted border token keeps dimmed edges readable on both light and dark surfaces without low opacity.
  let strokeColor = "var(--color-indicator)";
  if (isSelected) {
    strokeWidth = baseWidth + 0.6;
    strokeColor = "var(--color-fg-strong)";
  } else if (dimmed) {
    strokeWidth = Math.max(1.1, baseWidth * 0.72);
    strokeColor = "var(--color-line-strong)";
  }
  return {
    weight,
    side: data?.bidirectionalSide ?? 0,
    isSelected,
    dimmed,
    showChip: data?.showChip !== false,
    strokeWidth,
    strokeColor,
  };
}

export function MentionGraphEdge({
  id,
  sourceX,
  sourceY,
  sourcePosition,
  targetX,
  targetY,
  targetPosition,
  data,
  selected,
}: EdgeProps<MentionFlowEdge>) {
  const visuals = edgeVisuals(data, selected);
  const { weight, isSelected, dimmed } = visuals;

  const [bezierPath, bezierX, bezierY] = getBezierPath({
    sourceX,
    sourceY,
    sourcePosition,
    targetX,
    targetY,
    targetPosition,
  });

  const separated =
    visuals.side !== 0
      ? buildSeparatedEdgePath({ sourceX, sourceY, targetX, targetY, side: visuals.side })
      : { path: bezierPath, arrowPath: null, labelX: bezierX, labelY: bezierY };
  const { strokeColor, strokeWidth } = visuals;

  return (
    <>
      <BaseEdge
        id={id}
        interactionWidth={EDGE_INTERACTION_WIDTH}
        path={separated.path}
        style={{
          stroke: strokeColor,
          strokeWidth,
          transition: "stroke 120ms var(--ease-out)",
        }}
      />
      {separated.arrowPath ? (
        <path
          aria-hidden="true"
          d={separated.arrowPath}
          fill="none"
          pointerEvents="none"
          stroke={strokeColor}
          strokeLinecap="round"
          strokeLinejoin="round"
          strokeWidth={1.5}
        />
      ) : null}
      {visuals.showChip ? (
        <EdgeLabelRenderer>
          <div
            className={cn(
              "nodrag nopan pointer-events-none absolute select-none",
              isSelected && "z-20"
            )}
            data-edge-id={id}
            data-slot="mention-edge-chip"
            style={{
              transform: `translate(-50%, -50%) translate(${separated.labelX}px, ${separated.labelY}px)`,
            }}
          >
            <span
              className={cn(
                "inline-flex h-4.5 min-w-4.5 items-center justify-center rounded-xxs border px-1 text-micro font-medium tabular-nums",
                edgeChipClass(isSelected, dimmed)
              )}
            >
              {weight}
            </span>
          </div>
        </EdgeLabelRenderer>
      ) : null}
    </>
  );
}

/** Syncs the XYFlow viewport whenever panel dimensions, node init, or topology settle. */
export function MentionGraphViewport({
  viewport,
  layoutKey,
}: {
  viewport: GraphViewport;
  layoutKey: string;
}) {
  const flow = useReactFlow();
  const nodesInitialized = useNodesInitialized();
  const { x, y, zoom } = viewport;
  // Layout and node measurement changes re-apply the same target viewport.
  useEffect(() => {
    void flow.setViewport({ x, y, zoom }, { duration: 0 });
  }, [flow, layoutKey, nodesInitialized, x, y, zoom]);
  return null;
}

export function MentionGraphControls({
  reducedMotion,
  defaultViewport,
}: {
  reducedMotion: boolean;
  defaultViewport: GraphViewport;
}) {
  const flow = useReactFlow();
  const duration = reducedMotion ? 0 : 180;

  return (
    <Panel position="top-right">
      <div
        aria-label="Graph viewport controls"
        className="flex flex-col gap-0.5 rounded-md border border-line bg-elevated p-0.5 shadow-card"
        data-slot="mention-graph-controls"
      >
        <Button
          aria-label="Zoom in"
          onClick={() => void flow.zoomIn({ duration })}
          size="icon-xs"
          type="button"
          variant="quiet"
        >
          <ZoomIn aria-hidden="true" className="size-3.5" />
        </Button>
        <Button
          aria-label="Zoom out"
          onClick={() => void flow.zoomOut({ duration })}
          size="icon-xs"
          type="button"
          variant="quiet"
        >
          <ZoomOut aria-hidden="true" className="size-3.5" />
        </Button>
        <Button
          aria-label="Reset graph view"
          onClick={() => void flow.setViewport(defaultViewport, { duration })}
          size="icon-xs"
          type="button"
          variant="quiet"
        >
          <Maximize aria-hidden="true" className="size-3.5" />
        </Button>
      </div>
    </Panel>
  );
}
