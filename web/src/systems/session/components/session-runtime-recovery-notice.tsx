import * as m from "@compozy/i18n/messages/transcript";
import { useLocale } from "@compozy/i18n/react";
import { Alert, AlertMeta, AlertTitle, Spinner } from "@compozy/ui";

import type { SessionRuntimePayload } from "../types";

type SessionRuntimeRecoveryReason = NonNullable<
  NonNullable<SessionRuntimePayload["recovery"]>["reason"]
>;

export interface SessionRuntimeRecoveryNoticeProps {
  attempt?: number;
  maxAttempts?: number;
  reason?: SessionRuntimeRecoveryReason;
}

export function SessionRuntimeRecoveryNotice({
  attempt,
  maxAttempts,
  reason,
}: SessionRuntimeRecoveryNoticeProps) {
  const locale = useLocale();

  const hasAttempt =
    typeof attempt === "number" &&
    Number.isInteger(attempt) &&
    attempt > 0 &&
    typeof maxAttempts === "number" &&
    Number.isInteger(maxAttempts) &&
    maxAttempts >= attempt;
  const waitingForSignIn = reason === "provider_auth";

  return (
    <Alert
      aria-live="polite"
      className="my-3 w-full"
      data-testid="session-runtime-recovery"
      role="status"
      variant="warning"
    >
      <Spinner aria-hidden="true" className="size-3.5" />
      <AlertTitle>
        {waitingForSignIn
          ? m.transcript_waiting_for_the_provider_sign_in({}, { locale })
          : m.transcript_reconnecting_to_the_agent({}, { locale })}
      </AlertTitle>
      {hasAttempt ? (
        <AlertMeta data-testid="session-runtime-recovery-attempt">
          {waitingForSignIn ? m.transcript_retrying_automatically({}, { locale }) : null}
          {m.transcript_attempt({}, { locale })} {attempt} {m.transcript_of({}, { locale })}{" "}
          {maxAttempts}
        </AlertMeta>
      ) : null}
    </Alert>
  );
}
