import { Skeleton } from "@compozy/ui";
import { lazy, Suspense } from "react";

import type { PanelBlock } from "../../types";

// The canvas library loads only when a panel draws a graph.
const GraphCanvasBlock = lazy(() =>
  import("./graph-block").then(module => ({ default: module.GraphBlock }))
);

/** `graph` through the registry: the read-only canvas, loaded on first use. */
export function GraphBlock({ block }: { block: PanelBlock }) {
  return (
    <Suspense
      fallback={
        <div aria-busy="true" className="flex flex-col gap-2" data-slot="panel-graph-block">
          <Skeleton className="h-7 w-40 rounded-md" />
          <Skeleton className="h-52 w-full rounded-md" />
        </div>
      }
    >
      <GraphCanvasBlock block={block} />
    </Suspense>
  );
}
