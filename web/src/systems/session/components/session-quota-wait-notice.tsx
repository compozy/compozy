import * as m from "@compozy/i18n/messages/transcript";
import { useLocale } from "@compozy/i18n/react";
import { ArrowRightLeft, Hourglass } from "@compozy/ui/icons";

import { Alert, AlertActions, AlertDescription, AlertTitle, Button, Spinner } from "@compozy/ui";

import { useQuotaWaitClock } from "../hooks/use-quota-wait-clock";
import { sessionQuotaNotice, type SessionQuotaAccounts } from "../lib/session-quota-notice";
import type { SessionQuotaWait } from "../lib/session-quota-wait";

export interface SessionQuotaWaitNoticeProps {
  wait: SessionQuotaWait;
  accounts: SessionQuotaAccounts;
  /** Opens the handoff to another agent; omitted where no dialog can open. */
  onContinueWithAgent?: () => void;
  /** Stops the wait; omitted when the reader cannot act on the session. */
  onCancel?: () => void;
  /** The request to stop the wait is on the wire. */
  isCanceling?: boolean;
}

/**
 * The session has no quota and waits, so nothing in the operator's work failed: the notice takes the
 * place of the refusal's error. It says what happens next and when, and offers the two ways out.
 * The daemon owns the state, and the notice stays until the daemon says that the wait ended.
 */
export function SessionQuotaWaitNotice({
  wait,
  accounts,
  onContinueWithAgent,
  onCancel,
  isCanceling = false,
}: SessionQuotaWaitNoticeProps) {
  const locale = useLocale();
  const now = useQuotaWaitClock(wait.state !== "continuing" && Boolean(wait.until));
  const { title, text, busy, cancelable } = sessionQuotaNotice(wait, accounts, now, locale);
  const canContinue = !busy && onContinueWithAgent !== undefined;
  const canCancel = cancelable && onCancel !== undefined;

  return (
    <Alert
      aria-label={title}
      className="my-3 w-full"
      data-quota-wait={wait.state}
      data-testid="session-quota-wait"
      role="group"
      variant="warning"
    >
      {busy ? (
        <Spinner aria-hidden="true" className="size-3.5" />
      ) : (
        <Hourglass aria-hidden="true" className="size-3.5" />
      )}
      {/* Only the title is live: a countdown that announced each minute would interrupt a reader. */}
      <AlertTitle aria-live="polite" data-testid="session-quota-wait-title" role="status">
        {title}
      </AlertTitle>
      <AlertDescription data-testid="session-quota-wait-text">{text}</AlertDescription>
      {canContinue || canCancel ? (
        <AlertActions>
          {canContinue ? (
            <Button
              data-testid="session-quota-wait-continue"
              onClick={onContinueWithAgent}
              size="sm"
              type="button"
              variant="neutral"
            >
              <ArrowRightLeft aria-hidden="true" className="size-3" />
              {m.transcript_continue_with_another_agent({}, { locale })}
            </Button>
          ) : null}
          {canCancel ? (
            <Button
              aria-busy={isCanceling}
              data-testid="session-quota-wait-cancel"
              disabled={isCanceling}
              onClick={onCancel}
              size="sm"
              type="button"
              variant="ghost"
            >
              {isCanceling ? <Spinner aria-hidden="true" className="size-3" /> : null}
              {m.transcript_quota_dont_continue({}, { locale })}
            </Button>
          ) : null}
        </AlertActions>
      ) : null}
    </Alert>
  );
}
