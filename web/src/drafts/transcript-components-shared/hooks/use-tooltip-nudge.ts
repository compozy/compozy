import { useLayoutEffect, useRef } from "react";

import { computeTooltipNudge } from "../viz/chart-helpers";

/**
 * Measures the tooltip after layout and nudges it back inside the chart root. The nudge is
 * written to the `--chart-tip-nudge` custom property on the tooltip node, so measuring never
 * re-renders.
 */
export function useTooltipNudge(options: {
  active: number | null;
  xPercent: number;
  flip: boolean;
  tagged: boolean;
}) {
  const { active, xPercent, flip, tagged } = options;
  const rootRef = useRef<HTMLDivElement>(null);
  const plotRef = useRef<HTMLDivElement>(null);
  const tipRef = useRef<HTMLDivElement>(null);

  useLayoutEffect(() => {
    const root = rootRef.current;
    const plot = plotRef.current;
    const tip = tipRef.current;
    if (!root || !plot || !tip || active === null) return;
    const nudge = computeTooltipNudge({
      rootRect: root.getBoundingClientRect(),
      plotRect: plot.getBoundingClientRect(),
      tipWidth: tip.offsetWidth,
      xPercent,
      flip,
      gap: tagged ? 8 : 14,
      margin: tagged ? 0 : 4,
    });
    tip.style.setProperty("--chart-tip-nudge", `${nudge}px`);
  }, [active, xPercent, flip, tagged]);

  return { rootRef, plotRef, tipRef };
}
