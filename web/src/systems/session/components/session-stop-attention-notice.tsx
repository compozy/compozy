import * as m from "@compozy/i18n/messages/transcript";
import { useLocale } from "@compozy/i18n/react";
import { RefreshCw, TriangleAlert } from "@compozy/ui/icons";

import { Alert, AlertActions, AlertDescription, AlertTitle, Button, Spinner } from "@compozy/ui";

import { STOP_VERIFICATION_FAILED_ATTENTION } from "../lib/session-stop-attention";

export interface SessionStopAttentionNoticeProps {
  /** A retry of the stop is on the wire or still landing. */
  isRetrying: boolean;
  /** The session stop action itself; omitted when the operator may not stop this session. */
  onRetry?: () => void;
}

/**
 * The daemon ran the whole stop ladder and still could not verify the agent
 * process is gone, so the session truthfully stays `stopping` and asks for
 * attention (US-009.AC-3, ADR-004 invariant 3). Warning, not destructive: nothing
 * in the operator's work failed. The only action is the one that exists — the
 * same session stop, again — and the notice stays until the daemon itself
 * reads `stopped`, never on acceptance, escalation, or a timer.
 */
export function SessionStopAttentionNotice({
  isRetrying,
  onRetry,
}: SessionStopAttentionNoticeProps) {
  const locale = useLocale();

  return (
    <Alert
      aria-live="polite"
      className="my-3 w-full"
      data-attention={STOP_VERIFICATION_FAILED_ATTENTION}
      data-testid="session-stop-attention"
      role="alert"
      variant="warning"
    >
      <TriangleAlert aria-hidden="true" className="size-3.5" />
      <AlertTitle data-testid="session-stop-attention-title">
        {m.transcript_couldnt_confirm_the_agent_stopped({}, { locale })}
      </AlertTitle>
      <AlertDescription data-testid="session-stop-attention-message">
        {m.transcript_compozy_os_will_keep_trying_you_can_also({}, { locale })}
      </AlertDescription>
      {onRetry ? (
        <AlertActions>
          <Button
            aria-busy={isRetrying}
            data-testid="session-stop-attention-retry"
            disabled={isRetrying}
            onClick={onRetry}
            size="sm"
            type="button"
            variant="neutral"
          >
            {isRetrying ? (
              <Spinner aria-hidden="true" className="size-3" />
            ) : (
              <RefreshCw aria-hidden="true" className="size-3" />
            )}
            {m.transcript_retry_stop({}, { locale })}
          </Button>
        </AlertActions>
      ) : null}
    </Alert>
  );
}
