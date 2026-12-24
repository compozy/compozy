import { Skeleton } from "@compozy/ui";
import { lazy, Suspense } from "react";

import type { GraphCanvasProps } from "./graph-canvas";

// The canvas library loads only when a screen draws a graph.
const Canvas = lazy(() =>
  import("./graph-canvas").then(module => ({ default: module.GraphCanvas }))
);

export function LazyGraphCanvas(props: GraphCanvasProps) {
  return (
    <Suspense
      fallback={<Skeleton className="w-full rounded-md" style={{ height: props.height }} />}
    >
      <Canvas {...props} />
    </Suspense>
  );
}
