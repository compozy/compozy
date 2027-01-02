import * as m from "@compozy/i18n/messages/transcript";
import { useLocale } from "@compozy/i18n/react";
import { ArrowRightLeft, Hourglass, Plus } from "@compozy/ui/icons";

import {
  Alert,
  AlertActions,
  AlertDescription,
  AlertTitle,
  Button,
  buttonVariants,
  Spinner,
} from "@compozy/ui";

import { useQuotaWaitClock } from "../hooks/use-quota-wait-clock";
import { sessionQuotaNotice, type SessionQuotaAccounts } from "../lib/session-quota-notice";
import type { SessionQuotaWait } from "../lib/session-quota-wait";

export interface SessionQuotaWaitNoticeProps {
  wait: SessionQuotaWait;
  accounts: SessionQuotaAccounts;
  /** Opens the handoff to another agent; omitted where no dialog can open. */
  onContinueWithAgent?: () => void;
  /** Opens the list of reserve models; omitted when a model there would have no effect. */
  onAddReserveModel?: () => void;
  /** Explains how to add a reserve model where the app cannot edit the list. */
  reserveDocsUrl?: string;
  /** Stops the wait; omitted when the reader cannot act on the session. */
  onCancel?: () => void;
  /** The request to stop the wait is on the wire. */
  isCanceling?: boolean;
}

/**
 * The session has no quota and waits, so nothing in the operator's work failed: the notice takes the
 * place of the refusal's error. It says what happens next and when, and offers the ways out.
 * The daemon owns the state, and the notice stays until the daemon says that the wait ended.
 */
export function SessionQuotaWaitNotice({
  wait,
  accounts,
  onContinueWithAgent,
  onAddReserveModel,
  reserveDocsUrl,
  onCancel,
  isCanceling = false,
}: SessionQuotaWaitNoticeProps) {
  const locale = useLocale();
  const back = wait.all_limited ? wait.next_selection_at : wait.until;
  const now = useQuotaWaitClock(wait.state !== "continuing" && Boolean(back));
  const { title, text, busy, cancelable } = sessionQuotaNotice(wait, accounts, now, locale);
  const needsReserve = !busy && !wait.all_limited;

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
      <QuotaWaitActions
        isCanceling={isCanceling}
        onAddReserveModel={needsReserve ? onAddReserveModel : undefined}
        onCancel={cancelable ? onCancel : undefined}
        onContinueWithAgent={busy ? undefined : onContinueWithAgent}
        reserveDocsUrl={needsReserve ? reserveDocsUrl : undefined}
      />
    </Alert>
  );
}

type QuotaWaitActionsProps = Pick<
  SessionQuotaWaitNoticeProps,
  "onContinueWithAgent" | "onAddReserveModel" | "reserveDocsUrl" | "onCancel" | "isCanceling"
>;

/** The ways out that this wait permits now; nothing when it permits none. */
function QuotaWaitActions({
  onContinueWithAgent,
  onAddReserveModel,
  reserveDocsUrl,
  onCancel,
  isCanceling,
}: QuotaWaitActionsProps) {
  const locale = useLocale();
  if (!onContinueWithAgent && !onAddReserveModel && !reserveDocsUrl && !onCancel) return null;

  return (
    <AlertActions>
      {onContinueWithAgent ? (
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
      {onAddReserveModel ? (
        <Button
          data-testid="session-quota-wait-add-reserve"
          onClick={onAddReserveModel}
          size="sm"
          type="button"
          variant="neutral"
        >
          <Plus aria-hidden="true" className="size-3" />
          {m.transcript_limit_add_reserve({}, { locale })}
        </Button>
      ) : null}
      {reserveDocsUrl ? (
        <a
          className={buttonVariants({ size: "sm", variant: "neutral" })}
          data-testid="session-quota-wait-reserve-docs"
          href={reserveDocsUrl}
          rel="noreferrer"
          target="_blank"
        >
          {m.transcript_limit_reserve_docs({}, { locale })}
        </a>
      ) : null}
      {onCancel ? (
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
  );
}
