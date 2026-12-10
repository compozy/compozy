import { Button, PropertyRow } from "@compozy/ui";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { clearSessionSurface } from "../adapters/session-surface-api";
import { sessionSurfacesOptions } from "../lib/query-options";
import type { SessionPayload } from "../types";
import { SessionInspectorSection, SessionInspectorSectionHead } from "./session-inspector-section";

export function SessionInspectorSurfaces({ session }: { session: SessionPayload }) {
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
  if (!query.isError && !query.data?.length) return null;
  return (
    <SessionInspectorSection>
      <SessionInspectorSectionHead>Surfaces</SessionInspectorSectionHead>
      {query.isError ? (
        <p role="alert">Could not load surfaces.</p>
      ) : (
        query.data?.map(surface => (
          <div key={surface.surface_id}>
            <PropertyRow label="Surface" mono>
              {surface.surface_id}
            </PropertyRow>
            <PropertyRow label="Catalog" mono>
              {surface.catalog_id}
            </PropertyRow>
            <PropertyRow label="Revision">{surface.revision}</PropertyRow>
            <PropertyRow label="Components">{surface.component_count}</PropertyRow>
            <PropertyRow label="Origin" mono>
              {surface.origin}
            </PropertyRow>
            <Button
              size="sm"
              variant="outline"
              disabled={clear.isPending}
              onClick={() => clear.mutate({ id: surface.surface_id, revision: surface.revision })}
            >
              Clear
            </Button>
          </div>
        ))
      )}
      {clear.isError ? <p role="alert">Could not clear surface. Refresh and try again.</p> : null}
    </SessionInspectorSection>
  );
}
