import * as m from "@compozy/i18n/messages/session_inspector";
import { useLocale } from "@compozy/i18n/react";
import { PropertyRow } from "@compozy/ui";

import {
  sessionOriginLedgerValue,
  sessionRouteFailure,
  sessionSeedView,
} from "../lib/session-origin";
import { sessionPlacementView } from "../lib/session-placement";
import { sessionStartedBy } from "../lib/session-started-by";
import type { SessionPayload } from "../types";
import { SessionInspectorPlacement } from "./session-inspector-placement";
import {
  SessionInspectorStartedBy,
  type SessionInspectorStartedByProps,
} from "./session-inspector-started-by";
import { SessionInspectorSection, SessionInspectorSectionHead } from "./session-inspector-section";

/**
 * Where a session came from, on the inspection surface: the session that
 * started it, and for a continued or forked one the kind and anchor, the seed
 * the daemon used, and a bind-time `route_not_found` in the daemon's own words.
 * A session that runs through the provider proxy says so. The proxy selects an account for each
 * request, so no account is named. A session that Auto placed shows the
 * reason of that choice. A session without any of these facts renders nothing.
 */
export function SessionInspectorOriginSection({
  session,
  onOpenSession,
}: {
  session: SessionPayload;
  onOpenSession?: SessionInspectorStartedByProps["onOpenSession"];
}) {
  const locale = useLocale();

  const origin = sessionOriginLedgerValue(session, locale);
  const startedBy = sessionStartedBy(session.started_by);
  const routed = session.runtime?.provider_route === "proxy";
  const placement = sessionPlacementView(session.placement, locale);
  if (origin === null && startedBy === null && !routed && !placement) return null;
  const seed = origin === null ? null : sessionSeedView(session, locale);
  const routeFailure = origin === null ? null : sessionRouteFailure(session);
  return (
    <SessionInspectorSection data-testid="session-inspector-origin">
      <SessionInspectorSectionHead>
        {m.session_inspector_origin({}, { locale })}
      </SessionInspectorSectionHead>
      <div className="flex flex-col">
        {startedBy ? (
          <SessionInspectorStartedBy
            onOpenSession={onOpenSession}
            startedBy={startedBy}
            workspaceId={session.workspace_id || "@user"}
          />
        ) : null}
        {origin === null ? null : (
          <PropertyRow
            data-testid="ledger-origin"
            label={m.session_inspector_origin({}, { locale })}
            mono
          >
            {origin}
          </PropertyRow>
        )}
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
        {placement ? <SessionInspectorPlacement placement={placement} /> : null}
        {routed ? (
          <PropertyRow
            data-testid="ledger-account"
            label={m.session_inspector_account({}, { locale })}
          >
            {m.session_inspector_account_provider_proxy({}, { locale })}
          </PropertyRow>
        ) : null}
      </div>
    </SessionInspectorSection>
  );
}
