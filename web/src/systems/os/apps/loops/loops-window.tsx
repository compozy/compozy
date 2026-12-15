import { lazy, Suspense } from "react";

import { useTopbarSlot, type TopbarSlotValue } from "@compozy/ui";

import { useDesktop } from "../../hooks/use-desktop";
import { sameOsWindowRoute } from "../../lib/window-manager-route";
import type { OsWindowRoute } from "../../lib/os-types";
import { LoopsCatalogLocation } from "./loops-catalog-location";
import { LoopsWindowFallback } from "./loops-window-fallback";
import { parseLoopWindowLocation, type LoopWindowLocation } from "./loop-window-location";

const DEFAULT_LOOPS_ROUTE = { pathname: "/loops", search: {} } as const;
const EMPTY_TOPBAR_SLOT: TopbarSlotValue = {};

// A peer opening the catalog in a split needs only its listing. The window's
// Suspense boundary shows a route-specific fallback and clears any prior
// location's topbar slot while a lazy sub-route chunk loads.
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

function loopLocationSuspenseKey(parsed: LoopWindowLocation): string {
  switch (parsed.kind) {
    case "catalog":
    case "runs":
      return parsed.kind;
    case "run":
    case "run-diff":
      return `${parsed.kind}:${parsed.runId}`;
    case "configure":
    case "editor":
    case "run-form":
    case "detail":
      return `${parsed.kind}:${parsed.name}`;
  }
}

/**
 * Fallback while a lazy Loop sub-route chunk loads. Catalog and runs fallbacks
 * publish their own toolbar skeleton via `useTopbarSlot`; every other route
 * publishes an empty slot so the prior route's `topbar-back`, crumbs, and
 * actions are cleared synchronously before paint instead of staying clickable.
 */
function LoopLocationFallback({
  location,
  kind,
}: {
  location: OsWindowRoute;
  kind: LoopWindowLocation["kind"];
}) {
  const hasToolbarFallback = kind === "catalog" || kind === "runs";
  useTopbarSlot(hasToolbarFallback ? null : EMPTY_TOPBAR_SLOT);
  return <LoopsWindowFallback route={location} />;
}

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
  const parsed = parseLoopWindowLocation(location);
  return (
    <Suspense
      key={loopLocationSuspenseKey(parsed)}
      fallback={<LoopLocationFallback kind={parsed.kind} location={location} />}
    >
      <LoopLocation parsed={parsed} />
    </Suspense>
  );
}

function LoopLocation({ parsed }: { parsed: LoopWindowLocation }) {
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
