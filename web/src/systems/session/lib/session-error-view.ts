import { parseProviderFailure, type AgentEventPayload } from "@compozy/client-core";
import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/transcript";

/** The failure kind of a turn that failed while its session stays usable. */
const TURN_FAILURE = "prompt_failure";

export interface SessionErrorView {
  title: string;
  description: string;
}

/** The cause and the next step in plain words. Null keeps the text of the provider alone. */
function failureWords(kind: string | null, locale: Locale): string | null {
  switch (kind) {
    case "invalid_model":
    case "model_unavailable":
      return m.transcript_the_provider_does_not_offer_this_model({}, { locale });
    case "content_policy":
      return m.transcript_the_provider_refused_the_content({}, { locale });
    case "transient":
      return m.transcript_the_provider_did_not_complete_the_request({}, { locale });
    case "missing_cli":
      return m.transcript_the_provider_command_line_tool_is_missing({}, { locale });
    case "rate_limited":
      return m.transcript_wait_for_the_provider_to_recover_then_send({}, { locale });
    case "not_authenticated":
      return m.transcript_sign_in_to_the_provider_again_then_send({}, { locale });
    case "credential_unresolved":
      return m.transcript_update_the_providers_bound_credential_in_settings_providers(
        {},
        { locale }
      );
    case "permission_denied":
      return m.transcript_check_the_providers_configuration_in_settings_providers_then(
        {},
        { locale }
      );
    default:
      return null;
  }
}

/** A failure that has no provider notice of its own, without raw JSON and daemon metadata. */
export function sessionErrorView(event: AgentEventPayload, locale: Locale): SessionErrorView {
  const failures = [event.error, event.failure?.summary, event.text].map(text =>
    parseProviderFailure(text)
  );
  const kind = failures.find(failure => failure.kind !== null)?.kind ?? null;
  const detail = failures.find(failure => failure.detail !== null)?.detail ?? null;
  const description = [failureWords(kind, locale), detail].filter(text => text !== null).join(" ");
  const turnOnly = event.failure?.kind === TURN_FAILURE && !event.stop_reason;
  return {
    title: turnOnly
      ? m.transcript_this_turn_failed({}, { locale })
      : m.transcript_session_failed({}, { locale }),
    description:
      description || m.transcript_the_session_stopped_before_completing_this_turn({}, { locale }),
  };
}
