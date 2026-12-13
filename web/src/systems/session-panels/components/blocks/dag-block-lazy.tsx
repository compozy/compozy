import { Skeleton } from "@compozy/ui";
import { lazy, Suspense } from "react";

import type { PanelBlock } from "../../types";

// The canvas library loads only when a panel draws a dependency map.
const DagCanvasBlock = lazy(() =>
  import("./dag-block").then(module => ({ default: module.DagBlock }))
);

/** `dag` through the registry: the read-only dependency map, loaded on first use. */
export function DagBlock({ block }: { block: PanelBlock }) {
  return (
    <Suspense
      fallback={
        <div aria-busy="true" className="flex flex-col gap-2" data-slot="panel-dag-block">
          <Skeleton className="h-7 w-40 rounded-md" />
          <Skeleton className="h-64 w-full rounded-lg" />
        </div>
      }
    >
      <DagCanvasBlock block={block} />
    </Suspense>
  );
}
