import { useMemo, type ReactNode } from "react";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import type { ComputerId } from "@/lib/computer-scope";

import { SurfaceScopeContext, type SessionSurfaceScope } from "./surface-scope-context";

/** Provides the owning session and its computer to surfaces rendered inside the transcript. */
export function SessionSurfaceScopeProvider({
  sessionId,
  workspaceId,
  computerId,
  children,
}: Omit<SessionSurfaceScope, "workspaceId" | "computerId"> & {
  workspaceId?: string | null;
  computerId?: ComputerId;
  children: ReactNode;
}) {
  const currentComputerId = useCurrentComputerId(computerId);
  const value = useMemo(
    () => ({ sessionId, workspaceId: workspaceId ?? "", computerId: currentComputerId }),
    [sessionId, workspaceId, currentComputerId]
  );
  return <SurfaceScopeContext value={value}>{children}</SurfaceScopeContext>;
}
