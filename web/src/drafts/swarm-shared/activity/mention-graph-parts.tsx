/**
 * Custom XYFlow node (regular, compact, and 24 px-on-screen avatar-only), separated
 * bidirectional edge with directional chevron, viewport fitter, and top-right zoom controls.
 * Dimmed state lowers contrast via muted text and border tokens (never low node opacity) so
 * unselected elements stay legible in both light and dark themes.
 */
import { Maximize, ZoomIn, ZoomOut } from "@compozy/ui/icons";
import {
  BaseEdge,
  EdgeLabelRenderer,
  Handle,
  Panel,
  Position,
  getBezierPath,
  useNodesInitialized,
  useReactFlow,
  type EdgeProps,
  type NodeProps,
} from "@xyflow/react";
import { useEffect, type KeyboardEvent } from "react";

import {
  Button,
  StateGlyph,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
  cn,
  type StateGlyphState,
} from "@compozy/ui";

import { AgentAvatar } from "../../always-on-agents-shared/agent-avatar";
import type { GraphViewport, MentionFlowEdge, MentionFlowNode } from "./graph-model";

const EDGE_INTERACTION_WIDTH = 28;
const PAIR_ENDPOINT_OFFSET_PX = 11;
const PAIR_CURVE_BOW_PX = 20;

function nodeGlyphState(state: MentionFlowNode["data"]["state"]): StateGlyphState | null {
  if (state === "operator") return null;
  if (state === "needs_answer" || state === "needs_approval") return "attention";
  if (state === "failed" || state === "stuck") return "failed";
  if (state === "working") return "running";
  if (state === "waiting_on") return "delegated";
  if (state === "retired") return "stopped";
  return "idle";
}

function NodeHandles() {
  return (
    <>
      <Handle
        className="pointer-events-none opacity-0"
        id="target-top"
        position={Position.Top}
        type="target"
      />
      <Handle
        className="pointer-events-none opacity-0"
        id="source-top"
        position={Position.Top}
        type="source"
      />
      <Handle
        className="pointer-events-none opacity-0"
        id="source-bottom"
        position={Position.Bottom}
        type="source"
      />
      <Handle
        className="pointer-events-none opacity-0"
        id="target-bottom"
        position={Position.Bottom}
        type="target"
      />
    </>
  );
}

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

export function MentionGraphNode({ data }: NodeProps<MentionFlowNode>) {
  const glyph = nodeGlyphState(data.state);
  const seed = data.role === "operator" ? "operator-you" : data.name;
  const isNeedsYou = data.state === "needs_answer" || data.state === "needs_approval";
  const isFailed = data.state === "failed" || data.state === "stuck";
  const isLead = data.role === "lead";

  const surfaceClass = data.dimmed
    ? "border-line-soft bg-canvas shadow-none"
    : isNeedsYou
      ? "border-attn/60 bg-canvas-soft shadow-card"
      : isFailed
        ? "border-destructive/50 bg-canvas-soft shadow-card"
        : data.selected
          ? "border-line-strong bg-selected shadow-card"
          : isLead
            ? "border-line-strong bg-canvas-soft shadow-card"
            : "border-line bg-canvas-soft shadow-card";

  const titleClass = data.dimmed ? "text-muted-foreground" : "text-fg-strong";

  const handleKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
    if (event.key !== "Enter" && event.key !== " ") return;
    event.preventDefault();
    event.stopPropagation();
    data.onSelectNode?.(data.name);
  };

  if (data.avatarOnly) {
    const tileSize = Math.max(32, data.avatarSize + 6);
    return (
      <Tooltip>
        <TooltipTrigger
          render={
            <div
              aria-label={`${data.displayName}, ${data.totalMentions} ${data.totalMentions === 1 ? "mention" : "mentions"}`}
              className={cn(
                "relative flex items-center justify-center overflow-visible rounded-full border outline-none transition-colors duration-fast ease-out focus-visible:shadow-focus-ring",
                surfaceClass,
                data.retired && "border-dashed"
              )}
              data-avatar-only="true"
              data-dim={data.dimmed ? "true" : undefined}
              data-node-name={data.name}
              data-slot="mention-graph-node"
              onBlur={() => data.onFocusNode?.(null)}
              onFocus={() => data.onFocusNode?.(data.name)}
              onKeyDown={handleKeyDown}
              style={{ width: tileSize, height: tileSize }}
              tabIndex={0}
            />
          }
        >
          <NodeHandles />
          <span className={data.dimmed ? "opacity-75" : undefined}>
            <AgentAvatar
              appearance={{ avatar: "generated", seed }}
              label={data.displayName}
              quietIdle
              size={data.avatarSize}
              state={glyph ?? undefined}
              still={data.reducedMotion || data.state !== "working"}
            />
          </span>
          {data.showName ? (
            <span
              className={cn(
                "pointer-events-none absolute top-full left-1/2 z-20 mt-1 rounded-xxs border px-1.5 py-0.5 text-micro leading-none font-medium whitespace-nowrap",
                data.dimmed
                  ? "border-line-soft bg-canvas text-muted-foreground"
                  : "border-line bg-elevated text-fg-strong shadow-card"
              )}
              data-slot="mention-node-floating-label"
              style={{
                transform: `translateX(-50%) scale(${data.labelScale.toFixed(2)})`,
                transformOrigin: "top center",
              }}
            >
              {data.displayName}
            </span>
          ) : null}
        </TooltipTrigger>
        <TooltipContent side="top">
          <span className="font-medium text-fg-strong">{data.displayName}</span>
          <span className="ml-1.5 text-subtle tabular-nums">
            {data.totalMentions} {data.totalMentions === 1 ? "mention" : "mentions"}
          </span>
        </TooltipContent>
      </Tooltip>
    );
  }

  if (data.compact) {
    return (
      <Tooltip>
        <TooltipTrigger
          render={
            <div
              className={cn(
                "relative flex h-[48px] w-[60px] flex-col items-center justify-center gap-0.5 rounded-md border px-1 outline-none transition-colors duration-fast ease-out focus-visible:shadow-focus-ring",
                surfaceClass,
                data.retired && "border-dashed"
              )}
              data-compact="true"
              data-dim={data.dimmed ? "true" : undefined}
              data-node-name={data.name}
              data-slot="mention-graph-node"
              onBlur={() => data.onFocusNode?.(null)}
              onFocus={() => data.onFocusNode?.(data.name)}
              onKeyDown={handleKeyDown}
              tabIndex={0}
            />
          }
        >
          <NodeHandles />
          <span className={data.dimmed ? "opacity-75" : undefined}>
            <AgentAvatar
              appearance={{ avatar: "generated", seed }}
              label={data.displayName}
              quietIdle
              size={24}
              state={glyph ?? undefined}
              still={data.reducedMotion || data.state !== "working"}
            />
          </span>
          <span
            className={cn(
              "w-full truncate text-center text-micro leading-tight font-medium",
              titleClass
            )}
          >
            {data.displayName}
          </span>
        </TooltipTrigger>
        <TooltipContent side="top">
          <span className="font-medium text-fg-strong">{data.displayName}</span>
          <span className="ml-1.5 text-subtle tabular-nums">
            {data.totalMentions} {data.totalMentions === 1 ? "mention" : "mentions"}
          </span>
        </TooltipContent>
      </Tooltip>
    );
  }

  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <div
            className={cn(
              "relative flex h-[40px] w-[98px] items-center gap-1.5 rounded-md border px-2 outline-none transition-colors duration-fast ease-out focus-visible:shadow-focus-ring",
              surfaceClass,
              data.retired && "border-dashed"
            )}
            data-dim={data.dimmed ? "true" : undefined}
            data-node-name={data.name}
            data-slot="mention-graph-node"
            onBlur={() => data.onFocusNode?.(null)}
            onFocus={() => data.onFocusNode?.(data.name)}
            onKeyDown={handleKeyDown}
            tabIndex={0}
          />
        }
      >
        <NodeHandles />
        <span className={data.dimmed ? "shrink-0 opacity-75" : "shrink-0"}>
          <AgentAvatar
            appearance={{ avatar: "generated", seed }}
            label={data.displayName}
            quietIdle
            size={20}
            state={glyph ?? undefined}
            still={data.reducedMotion || data.state !== "working"}
          />
        </span>
        <div className="flex min-w-0 flex-1 flex-col">
          <span className={cn("truncate text-small-body leading-tight font-medium", titleClass)}>
            {data.displayName}
          </span>
          <span className="flex items-center gap-1 text-micro leading-tight text-subtle tabular-nums">
            {isLead ? (
              <span>Lead</span>
            ) : glyph ? (
              <StateGlyph
                size="sm"
                state={glyph}
                still={data.reducedMotion || data.state !== "working"}
              />
            ) : null}
            <span>{data.totalMentions}</span>
          </span>
        </div>
      </TooltipTrigger>
      <TooltipContent side="top">
        {data.displayName} · {data.totalMentions}{" "}
        {data.totalMentions === 1 ? "mention" : "mentions"}
      </TooltipContent>
    </Tooltip>
  );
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
  const weight = data?.weight ?? 1;
  const side = data?.bidirectionalSide ?? 0;
  const isSelected = Boolean(selected || data?.selected);
  const dimmed = Boolean(data?.dimmed);
  const showChip = data?.showChip !== false;

  const [bezierPath, bezierX, bezierY] = getBezierPath({
    sourceX,
    sourceY,
    sourcePosition,
    targetX,
    targetY,
    targetPosition,
  });

  const separated =
    side !== 0
      ? buildSeparatedEdgePath({ sourceX, sourceY, targetX, targetY, side })
      : { path: bezierPath, arrowPath: null, labelX: bezierX, labelY: bezierY };

  const baseWidth = Math.min(3.2, 1.15 + weight * 0.36);
  const strokeWidth = isSelected ? baseWidth + 0.6 : dimmed ? Math.max(1.1, baseWidth * 0.72) : baseWidth;
  // Muted border token keeps dimmed edges readable on both light and dark surfaces without low opacity.
  const strokeColor = isSelected
    ? "var(--color-fg-strong)"
    : dimmed
      ? "var(--color-line-strong)"
      : "var(--color-indicator)";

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
      {showChip ? (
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
                isSelected
                  ? "border-line-strong bg-primary text-primary-foreground shadow-card"
                  : dimmed
                    ? "border-line-soft bg-canvas text-subtle"
                    : "border-line bg-elevated text-fg-2 shadow-card"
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
  useEffect(() => {
    void flow.setViewport(viewport, { duration: 0 });
  }, [flow, layoutKey, nodesInitialized, viewport.x, viewport.y, viewport.zoom]);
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
