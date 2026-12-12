import { use } from "react";

import { SurfaceScopeContext, type SessionSurfaceScope } from "../surface-scope-context";

/** Reads the owning session; surfaces render read-only when no scope is present. */
export function useSessionSurfaceScope(): SessionSurfaceScope | null {
  return use(SurfaceScopeContext);
}
