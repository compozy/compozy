import { Button, PropertyRow } from "@compozy/ui";
import * as m from "@compozy/i18n/messages/session_surfaces";
import { useLocale } from "@compozy/i18n/react";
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
  const locale = useLocale();
  const surfaces = useSessionInspectorSurfaces(session);
  if (!surfaces.loadFailed && !surfaces.surfaces.length) return null;
  return (
    <SessionInspectorSection>
      <SessionInspectorSectionHead>
        {m.session_surfaces_section_title({}, { locale })}
      </SessionInspectorSectionHead>
      {surfaces.loadFailed ? (
        <p role="alert">{m.session_surfaces_load_failed({}, { locale })}</p>
      ) : (
        surfaces.surfaces.map(surface => (
          <div key={surface.surface_id}>
            <PropertyRow label={m.session_surfaces_surface_label({}, { locale })} mono>
              {surface.surface_id}
            </PropertyRow>
            <PropertyRow label={m.session_surfaces_catalog_label({}, { locale })} mono>
              {surface.catalog_id}
            </PropertyRow>
            <PropertyRow label={m.session_surfaces_revision_label({}, { locale })}>
              {surface.revision}
            </PropertyRow>
            <PropertyRow label={m.session_surfaces_components_label({}, { locale })}>
              {surface.component_count}
            </PropertyRow>
            <PropertyRow label={m.session_surfaces_origin_label({}, { locale })} mono>
              {surface.origin}
            </PropertyRow>
            <Button
              size="sm"
              variant="outline"
              disabled={surfaces.clearing}
              onClick={() => surfaces.clearSurface(surface.surface_id, surface.revision)}
            >
              {m.session_surfaces_clear({}, { locale })}
            </Button>
          </div>
        ))
      )}
      {surfaces.clearFailed ? (
        <p role="alert">{m.session_surfaces_clear_failed({}, { locale })}</p>
      ) : null}
    </SessionInspectorSection>
  );
}
