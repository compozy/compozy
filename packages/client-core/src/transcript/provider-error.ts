import type { AgentEventPayload } from "../messages/event-payloads";

export type ProviderErrorDiagnosticPayload = NonNullable<AgentEventPayload["provider_error"]>;
export type ProviderErrorCode = "provider_auth_required" | "provider_rate_limited";

const CODES: ReadonlySet<string> = new Set<ProviderErrorCode>([
  "provider_auth_required",
  "provider_rate_limited",
]);

/** The actionable diagnostic of a prompt failure, or `null` when CompozyOS does not know it. */
export function providerErrorDiagnostic(
  event: AgentEventPayload
): (ProviderErrorDiagnosticPayload & { code: ProviderErrorCode }) | null {
  const diagnostic = event.provider_error;
  if (!diagnostic || typeof diagnostic !== "object" || !CODES.has(diagnostic.code)) {
    return null;
  }
  return { ...diagnostic, code: diagnostic.code as ProviderErrorCode };
}

export function isProviderErrorEvent(event: AgentEventPayload): boolean {
  return event.type === "error" && providerErrorDiagnostic(event) !== null;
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
