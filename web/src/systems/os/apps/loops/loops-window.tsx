import { lazy } from "react";

import { useDesktop } from "../../hooks/use-desktop";
import { sameOsWindowRoute } from "../../lib/window-manager-route";
import type { OsWindowRoute } from "../../lib/os-types";
import { LoopsCatalogLocation } from "./loops-catalog-location";
import { parseLoopWindowLocation } from "./loop-window-location";

const DEFAULT_LOOPS_ROUTE = { pathname: "/loops", search: {} } as const;

// A peer opening the catalog in a split needs only its listing. The pane's
// Suspense boundary already shows a route-specific fallback for every location.
const LoopConfigureLocation = lazy(() =>
  import("./loop-configure-location").then(module => ({ default: module.LoopConfigureLocation }))
);
const LoopDetailLocation = lazy(() =>
  import("./loop-detail-location").then(module => ({ default: module.LoopDetailLocation }))
);
const LoopEditorLocation = lazy(() =>
  import("./loop-editor-location").then(module => ({ default: module.LoopEditorLocation }))
);
const LoopRunDetailLocation = lazy(() =>
  import("./loop-run-detail-location").then(module => ({ default: module.LoopRunDetailLocation }))
);
const LoopRunDiffLocation = lazy(() =>
  import("./loop-run-diff-location").then(module => ({ default: module.LoopRunDiffLocation }))
);
const LoopRunFormLocation = lazy(() =>
  import("./loop-run-form-location").then(module => ({ default: module.LoopRunFormLocation }))
);
const LoopRunsLocation = lazy(() =>
  import("./loop-runs-location").then(module => ({ default: module.LoopRunsLocation }))
);

/**
 * Loops and Loop runs controller driven exclusively by the logical WM location.
 * Every location reads its data scope from the window (`useWindowDataWorkspace`):
 * a serialized `workspace` binding wins, so opening a bound Loop never changes
 * the shell's destination.
 */
export function LoopsWindow({ windowId }: { windowId: string }) {
  const location = useDesktop(
    (state): OsWindowRoute => state.windows[windowId]?.route ?? DEFAULT_LOOPS_ROUTE,
    (left, right) => left !== undefined && sameOsWindowRoute(left, right)
  );
  return <LoopLocation location={location} />;
}

function LoopLocation({ location }: { location: OsWindowRoute }) {
  const parsed = parseLoopWindowLocation(location);
  switch (parsed.kind) {
    case "run-diff":
      return <LoopRunDiffLocation runId={parsed.runId} search={parsed.search} />;
    case "run":
      return <LoopRunDetailLocation requestFocus={parsed.requestFocus} runId={parsed.runId} />;
    case "runs":
      return <LoopRunsLocation search={parsed.search} />;
    case "configure":
      return <LoopConfigureLocation name={parsed.name} />;
    case "editor":
      return <LoopEditorLocation name={parsed.name} />;
    case "run-form":
      return <LoopRunFormLocation name={parsed.name} />;
    case "detail":
      return <LoopDetailLocation name={parsed.name} />;
    case "catalog":
      return <LoopsCatalogLocation search={parsed.search} />;
  }
}
