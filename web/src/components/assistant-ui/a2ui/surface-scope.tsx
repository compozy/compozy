import { useMemo, type ReactNode } from "react";

import { SurfaceScopeContext, type SessionSurfaceScope } from "./surface-scope-context";

/** Provides the owning session to surfaces rendered inside the transcript. */
export function SessionSurfaceScopeProvider({
  sessionId,
  workspaceId,
  children,
}: Omit<SessionSurfaceScope, "workspaceId"> & {
  workspaceId?: string | null;
  children: ReactNode;
}) {
  const value = useMemo(
    () => ({ sessionId, workspaceId: workspaceId ?? "" }),
    [sessionId, workspaceId]
  );
  return <SurfaceScopeContext value={value}>{children}</SurfaceScopeContext>;
}
