import type { CSSProperties, ReactNode } from "react";

import { cn } from "../../../../lib/utils";

const TIP_W = 256;
const EDGE = 4;
const GAP = 8;
/** Room that a card with three lines needs under its anchor. */
const TIP_ROOM = 104;

export interface ChartTipAnchor {
  /** Middle of the marked item, in pixels of the plot. */
  x: number;
  top: number;
  bottom: number;
}

export interface ChartTipProps {
  anchor: ChartTipAnchor;
  plotWidth: number;
  plotHeight: number;
  className?: string;
  children: ReactNode;
}

function tipStyle({ x, top, bottom }: ChartTipAnchor, width: number, height: number) {
  const last = width - TIP_W;
  const left = Math.min(Math.max(x - TIP_W / 2, Math.min(EDGE, last)), last);
  const style: CSSProperties = { left, width: TIP_W };
  if (bottom + GAP + TIP_ROOM <= height + 30 || top < TIP_ROOM) style.top = bottom + GAP;
  else style.bottom = height - top + GAP;
  return style;
}

/**
 * The card beside a marked item. It repeats the accessible name of the item, so assistive
 * technology skips it. The plot must be `relative`.
 */
export function ChartTip({ anchor, plotWidth, plotHeight, className, children }: ChartTipProps) {
  return (
    <div
      aria-hidden="true"
      className={cn(
        "pointer-events-none absolute z-30 flex flex-col gap-1 rounded-md bg-elevated px-3 py-2 text-meta text-muted-foreground shadow-overlay",
        className
      )}
      data-slot="run-chart-tip"
      style={tipStyle(anchor, plotWidth, plotHeight)}
    >
      {children}
    </div>
  );
}
