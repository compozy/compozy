/** Token colors of a trace bar. A bar has a tint, an edge, and a strong mark. */
import type { CSSProperties } from "react";

import type { TraceNode } from "./trace-model";

const MODEL = "var(--color-group-6)";
const CALL = "var(--color-group-2)";
const HATCH =
  "repeating-linear-gradient(-45deg, var(--color-line-strong) 0 1.5px, transparent 1.5px 5px)";

function mix(color: string, percent: number): string {
  return `color-mix(in srgb, ${color} ${percent}%, transparent)`;
}

export interface TracePaint {
  fill: string;
  edge: string;
  mark: string;
}

const NEUTRAL: TracePaint = {
  fill: "var(--color-surface-2)",
  edge: "var(--color-line-strong)",
  mark: "var(--color-subtle)",
};

function inked(color: string, tint = 18): TracePaint {
  return { fill: mix(color, tint), edge: mix(color, 52), mark: mix(color, 80) };
}

type PaintedNode = Pick<TraceNode, "kind" | "turnKind" | "state" | "color">;

export function tracePaint(node: PaintedNode): TracePaint {
  if (node.state === "failed") return inked("var(--color-destructive)", 16);
  if (node.turnKind === "ask") return inked("var(--color-attn)", 20);
  if (node.turnKind === "wait") return { ...NEUTRAL, fill: HATCH };
  if (node.state === "stopped" || node.state === "unknown") return NEUTRAL;
  if (node.color) return inked(node.color);
  if (node.kind === "model") return inked(MODEL);
  if (node.kind === "call") return inked(CALL);
  return NEUTRAL;
}

/** The end of these bars is not the end of the work, so their edge is dashed. */
export function hasOpenEdge(node: Pick<TraceNode, "state">): boolean {
  return node.state === "background" || node.state === "unknown";
}

export function paintVars(paint: TracePaint): CSSProperties {
  return {
    "--trace-fill": paint.fill,
    "--trace-edge": paint.edge,
    "--trace-mark": paint.mark,
  } as CSSProperties;
}
