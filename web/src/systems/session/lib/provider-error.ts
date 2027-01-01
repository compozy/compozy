import type { AgentEventPayload } from "@compozy/client-core";
import { type ProviderErrorCode, providerErrorDiagnostic } from "@compozy/client-core/transcript";
import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_status";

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

const NEXT_ACTIONS: ReadonlySet<string> = new Set<ProviderErrorNextAction>([
  "login",
  "bind_secret",
  "inspect",
  "retry",
  "handoff",
]);

function validInstant(value: string | null | undefined): string | null {
  return typeof value === "string" && Number.isFinite(Date.parse(value)) ? value : null;
}

export function providerErrorView(
  event: AgentEventPayload,
  locale: Locale
): ProviderErrorView | null {
  const diagnostic = providerErrorDiagnostic(event);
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
