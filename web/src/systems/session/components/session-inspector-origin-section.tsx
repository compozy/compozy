import * as m from "@compozy/i18n/messages/session_inspector";
import { useLocale } from "@compozy/i18n/react";
import { PropertyRow } from "@compozy/ui";

import {
  sessionOriginLedgerValue,
  sessionRouteFailure,
  sessionSeedView,
} from "../lib/session-origin";
import type { SessionPayload } from "../types";
import { SessionInspectorSection, SessionInspectorSectionHead } from "./session-inspector-section";

/**
 * Where a continued or forked session came from, on the inspection surface:
 * the kind and anchor, the seed the daemon used, and a bind-time
 * `route_not_found` in the daemon's own words. Roots, spawned children,
 * provenance and recovery sessions render nothing.
 */
export function SessionInspectorOriginSection({ session }: { session: SessionPayload }) {
  const locale = useLocale();

  const origin = sessionOriginLedgerValue(session, locale);
  if (origin === null) return null;
  const seed = sessionSeedView(session, locale);
  const routeFailure = sessionRouteFailure(session);
  return (
    <SessionInspectorSection data-testid="session-inspector-origin">
      <SessionInspectorSectionHead>
        {m.session_inspector_origin({}, { locale })}
      </SessionInspectorSectionHead>
      <div className="flex flex-col">
        <PropertyRow
          data-testid="ledger-origin"
          label={m.session_inspector_origin({}, { locale })}
          mono
        >
          {origin}
        </PropertyRow>
        {seed ? (
          <PropertyRow
            data-testid="ledger-seed"
            label={m.session_inspector_seed({}, { locale })}
            mono
            valueTitle={seed.detail ?? seed.label}
          >
            {seed.label}
          </PropertyRow>
        ) : null}
        {routeFailure ? (
          <PropertyRow
            data-testid="ledger-route-failure"
            label={m.session_inspector_route({}, { locale })}
            valueTitle={routeFailure}
          >
            <span className="truncate text-destructive">{routeFailure}</span>
          </PropertyRow>
        ) : null}
      </div>
    </SessionInspectorSection>
  );
}
