import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";

import { clearSessionSurface, fetchSessionSurfaces } from "../adapters/session-surface-api";
import { sessionSurfacesOptions } from "../lib/query-options";
import type { SessionPayload } from "../types";

type SurfaceInventoryEntry = Awaited<ReturnType<typeof fetchSessionSurfaces>>[number];

export interface SessionInspectorSurfacesView {
  surfaces: readonly SurfaceInventoryEntry[];
  loadFailed: boolean;
  clearing: boolean;
  clearFailed: boolean;
  clearSurface: (surfaceId: string, revision: number) => void;
}

/** Owns the inspector surface inventory read and its operator clear. */
export function useSessionInspectorSurfaces(session: SessionPayload): SessionInspectorSurfacesView {
  const computerId = useCurrentComputerId(session.computerId);
  const workspaceId = session.workspace_id ?? "";
  const queryClient = useQueryClient();
  const options = sessionSurfacesOptions(workspaceId, session.id, computerId);
  const query = useQuery(options);
  const clear = useMutation({
    mutationFn: ({ id, revision }: { id: string; revision: number }) =>
      clearSessionSurface(workspaceId, session.id, id, revision, computerId),
    onSettled: () => queryClient.invalidateQueries({ queryKey: options.queryKey }),
  });
  return {
    surfaces: query.data ?? [],
    loadFailed: query.isError,
    clearing: clear.isPending,
    clearFailed: clear.isError,
    clearSurface: (surfaceId, revision) => clear.mutate({ id: surfaceId, revision }),
  };
}
