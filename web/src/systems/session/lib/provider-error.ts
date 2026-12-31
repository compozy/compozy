import type { AgentEventPayload } from "@compozy/client-core";
import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_status";
import type { ProviderErrorDiagnosticPayload } from "../types";

export type ProviderErrorCode = "provider_auth_required" | "provider_rate_limited";
/** Next actions the daemon emits; anything else renders the neutral `inspect` step. */
/** `handoff` offers continuing the session with another agent or route (user sessions only). */
export type ProviderErrorNextAction = "login" | "bind_secret" | "inspect" | "retry" | "handoff";

export interface ProviderErrorView {
  code: ProviderErrorCode;
  provider: string;
  nextAction: ProviderErrorNextAction;
  occurrenceCount: number;
  firstSeenAt: string | null;
  /** When the provider accepts work again. Null when the provider did not say. */
  retryAt: string | null;
}

const CODES: ReadonlySet<string> = new Set<ProviderErrorCode>([
  "provider_auth_required",
  "provider_rate_limited",
]);
const NEXT_ACTIONS: ReadonlySet<string> = new Set<ProviderErrorNextAction>([
  "login",
  "bind_secret",
  "inspect",
  "retry",
  "handoff",
]);

function knownDiagnostic(
  event: AgentEventPayload
): (ProviderErrorDiagnosticPayload & { code: ProviderErrorCode }) | null {
  const diagnostic = event.provider_error;
  if (!diagnostic || typeof diagnostic !== "object" || !CODES.has(diagnostic.code)) {
    return null;
  }
  return { ...diagnostic, code: diagnostic.code as ProviderErrorCode };
}

function validInstant(value: string | null | undefined): string | null {
  return typeof value === "string" && Number.isFinite(Date.parse(value)) ? value : null;
}

export function providerErrorView(
  event: AgentEventPayload,
  locale: Locale
): ProviderErrorView | null {
  const diagnostic = knownDiagnostic(event);
  if (!diagnostic) {
    return null;
  }
  const count = diagnostic.occurrence_count;
  return {
    code: diagnostic.code,
    provider: diagnostic.provider?.trim() || m.session_status_the_provider({}, { locale }),
    nextAction: NEXT_ACTIONS.has(diagnostic.next_action)
      ? (diagnostic.next_action as ProviderErrorNextAction)
      : "inspect",
    occurrenceCount: Number.isFinite(count) && count >= 1 ? Math.floor(count) : 1,
    firstSeenAt: validInstant(diagnostic.first_seen_at),
    retryAt: validInstant(diagnostic.retry_at),
  };
}

export function isProviderErrorEvent(event: AgentEventPayload): boolean {
  return event.type === "error" && knownDiagnostic(event) !== null;
}

/**
 * A refusal that put the session in a quota wait. The session notice and the wait marker tell it, so
 * it is not a failure of the turn. An event from before this flag stays an error.
 */
export function isQuotaWaitRefusal(event: AgentEventPayload): boolean {
  return event.type === "error" && event.provider_error?.quota_wait === true;
}

const PROVIDER_FAILURE_MARKER = "transcript_marker.provider_failure";

/** The daemon's `provider_failure` marker, recorded beside the turn's raw `error` event. */
export function isProviderFailureMarker(event: AgentEventPayload): boolean {
  return (
    event.type === "transcript_marker.created" &&
    (event.marker?.kind ?? event.title) === PROVIDER_FAILURE_MARKER
  );
}

/** Either record of one provider failure: the diagnostic `error` event or its marker. */
export function isProviderFailureRecord(event: AgentEventPayload): boolean {
  return isProviderErrorEvent(event) || isProviderFailureMarker(event);
}
