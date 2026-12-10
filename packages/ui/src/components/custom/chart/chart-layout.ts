import type { CSSProperties } from "react";

/** Plot height in px, or `"fill"` to grow with a flex or grid parent that owns the height. */
export type ChartPlotHeight = number | "fill";

export interface PlotSizing {
  /** Classes for the chart grid: the plot row takes the free space when the height is `"fill"`. */
  gridClass: string;
  /** Classes for the plot node. */
  plotClass: string;
  /** Inline size for the plot node. */
  plotStyle: CSSProperties | undefined;
}

export function plotSizing(height: ChartPlotHeight): PlotSizing {
  if (height === "fill") {
    return {
      gridClass: "min-h-0 flex-1 grid-rows-[minmax(0,1fr)_auto]",
      plotClass: "h-full min-h-0",
      plotStyle: undefined,
    };
  }
  return { gridClass: "", plotClass: "", plotStyle: { height } };
}
