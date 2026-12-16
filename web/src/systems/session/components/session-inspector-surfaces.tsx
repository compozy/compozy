import { Button, PropertyRow } from "@compozy/ui";
import { QueryClientContext } from "@tanstack/react-query";
import { useContext } from "react";

import { useSessionInspectorSurfaces } from "../hooks/use-session-inspector-surfaces";
import type { SessionPayload } from "../types";
import { SessionInspectorSection, SessionInspectorSectionHead } from "./session-inspector-section";

/**
 * The inspector renders inside windows that may not own a query client (a
 * focused section preview, a story). Without one, the live inventory query has
 * nothing to read from, so the section stays absent instead of throwing.
 */
export function SessionInspectorSurfaces({ session }: { session: SessionPayload }) {
  const queryClient = useContext(QueryClientContext);
  if (!queryClient) return null;
  return <SessionInspectorSurfacesView session={session} />;
}

function SessionInspectorSurfacesView({ session }: { session: SessionPayload }) {
  const surfaces = useSessionInspectorSurfaces(session);
  if (!surfaces.loadFailed && !surfaces.surfaces.length) return null;
  return (
    <SessionInspectorSection>
      <SessionInspectorSectionHead>Surfaces</SessionInspectorSectionHead>
      {surfaces.loadFailed ? (
        <p role="alert">Could not load surfaces.</p>
      ) : (
        surfaces.surfaces.map(surface => (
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
              disabled={surfaces.clearing}
              onClick={() => surfaces.clearSurface(surface.surface_id, surface.revision)}
            >
              Clear
            </Button>
          </div>
        ))
      )}
      {surfaces.clearFailed ? (
        <p role="alert">Could not clear surface. Refresh and try again.</p>
      ) : null}
    </SessionInspectorSection>
  );
}
