import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/transcript";
import { useLocale } from "@compozy/i18n/react";
import { AlertCircle, ArrowRightLeft } from "@compozy/ui/icons";
import { type ReactNode, use } from "react";

import { Button, HelpTip, Marker, MarkerMeta } from "@compozy/ui";

import { SessionDeriveContext } from "../contexts/session-derive-context-value";
import { formatMessageTimestamp } from "../lib/format-timestamp";
import type { ProviderErrorView } from "../lib/provider-error";
import { formatLaterReturn } from "../lib/session-later";
import { ClusterCount } from "./marker-cluster-count";

const PROVIDER_ERROR_CAUSE = (locale: Locale): Record<ProviderErrorView["code"], string> => ({
  get provider_auth_required() {
    return m.transcript_this_turn_stopped_because_the_provider_rejected_the({}, { locale });
  },
  get provider_rate_limited() {
    return m.transcript_this_turn_stopped_because_the_provider_is_limiting({}, { locale });
  },
});

// Public CLI invocation shown to the operator as the next step; it carries no credential.
const PROVIDER_STATUS_CLI_HINT = "compozy provider auth status <provider> --remote";

// One next step per daemon next_action; `inspect` doubles as the fallback for unknown values.
const PROVIDER_ERROR_NEXT_STEP = (
  locale: Locale
): Record<ProviderErrorView["nextAction"], ReactNode> => ({
  get login() {
    return (
      <>
        {m.transcript_sign_in_to_the_provider_again_then_send({}, { locale })}{" "}
        <HelpTip label={m.transcript_how_to_check_sign_in({}, { locale })} className="align-middle">
          {m.transcript_to_check_from_a_terminal_run({}, { locale })}{" "}
          <code className="font-mono" data-testid="provider-error-command">
            {PROVIDER_STATUS_CLI_HINT}
          </code>
          .
        </HelpTip>
      </>
    );
  },
  get bind_secret() {
    return m.transcript_update_the_providers_bound_credential_in_settings_providers({}, { locale });
  },
  get inspect() {
    return m.transcript_check_the_providers_configuration_in_settings_providers_then(
      {},
      { locale }
    );
  },
  get retry() {
    return m.transcript_wait_for_the_provider_to_recover_then_send({}, { locale });
  },
  get handoff() {
    return m.transcript_continue_this_session_with_another_agent_or_route({}, { locale });
  },
});

function providerErrorSubject(view: ProviderErrorView, locale: Locale): string {
  if (view.code === "provider_rate_limited") {
    return m.transcript_provider_is_rate_limited({ provider: view.provider }, { locale });
  }
  switch (view.nextAction) {
    case "login":
      return m.transcript_provider_needs_sign_in({ provider: view.provider }, { locale });
    case "bind_secret":
      return m.transcript_provider_credential_needs_updating(
        { provider: view.provider },
        { locale }
      );
    default:
      return m.transcript_provider_authentication_failed({ provider: view.provider }, { locale });
  }
}

function providerErrorOccurrence(view: ProviderErrorView, locale: Locale): string | null {
  if (view.occurrenceCount <= 1) {
    return null;
  }
  const since = view.firstSeenAt
    ? formatMessageTimestamp(Date.parse(view.firstSeenAt), locale)
    : "";
  return since
    ? m.transcript_occurrence_count_times_since_since(
        {
          occurrence_count: view.occurrenceCount,
          since,
        },
        { locale }
      )
    : m.transcript_occurrence_count_times({ occurrence_count: view.occurrenceCount }, { locale });
}

/**
 * Turn-level provider failure the session survives: same danger marker anatomy as a
 * session failure, but the sentence names the provider and the daemon's next action.
 * A `handoff` step offers the Continue dialog for this session — an offer, never an
 * automatic switch — when a dialog host is mounted around the transcript.
 */
export function ProviderErrorNotice({ view, count }: { view: ProviderErrorView; count: number }) {
  const locale = useLocale();

  const occurrence = providerErrorOccurrence(view, locale);
  const requestContinue = use(SessionDeriveContext);
  return (
    <Marker
      role="alert"
      data-testid="session-error-notice"
      data-provider-error={view.code}
      data-provider-next-action={view.nextAction}
      tone="destructive"
      icon={<AlertCircle />}
    >
      <b data-testid="provider-error-subject">{providerErrorSubject(view, locale)}</b> —{" "}
      <span data-testid="session-error-detail">
        {PROVIDER_ERROR_CAUSE(locale)[view.code]}{" "}
        {PROVIDER_ERROR_NEXT_STEP(locale)[view.nextAction]}
      </span>
      {view.retryAt ? (
        <>
          {" "}
          <span data-testid="provider-error-reset">
            {m.transcript_the_provider_accepts_requests_again(
              { time: formatLaterReturn(view.retryAt, locale) },
              { locale }
            )}
          </span>
        </>
      ) : null}
      {occurrence ? (
        <>
          {" "}
          <MarkerMeta data-testid="provider-error-occurrence">{occurrence}</MarkerMeta>
        </>
      ) : null}
      <ClusterCount count={count} />
      {view.nextAction === "handoff" && requestContinue ? (
        <span className="mt-1 flex">
          <Button
            className="text-muted-foreground hover:text-fg"
            data-testid="provider-error-continue"
            onClick={() => requestContinue()}
            size="xs"
            type="button"
            variant="ghost"
          >
            <ArrowRightLeft aria-hidden="true" />
            {m.transcript_continue_with_another_agent({}, { locale })}
          </Button>
        </span>
      ) : null}
    </Marker>
  );
}
