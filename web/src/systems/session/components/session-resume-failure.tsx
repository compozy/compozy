import * as m from "@compozy/i18n/messages/transcript";
import { useLocale } from "@compozy/i18n/react";
import { RefreshCw, TriangleAlert, X } from "@compozy/ui/icons";
import { useEffect, useEffectEvent } from "react";

import { Alert, AlertActions, AlertDescription, AlertTitle, Button, Spinner } from "@compozy/ui";

export interface SessionResumeFailureProps {
  sessionId: string;
  message: string;
  missingProvider: string | null;
  agentName?: string | null;
  isRetrying: boolean;
  onRetry: () => void;
  onDismiss: () => void;
  title?: string;
  retryLabel?: string;
  showDismiss?: boolean;
}

/**
 * The ONE banner the transcript budget allows — a session-level failure above
 * the transcript, composed from the danger `Alert`: a plain sentence and the
 * recovery actions. The session id and agent ride on data attributes (the id
 * is in the URL, and copying it belongs to the window overflow menu).
 */
export function SessionResumeFailure({
  sessionId,
  message,
  missingProvider,
  agentName,
  isRetrying,
  onRetry,
  onDismiss,
  title: providedTitle,
  retryLabel: providedRetryLabel,
  showDismiss = true,
}: SessionResumeFailureProps) {
  const locale = useLocale();
  const title = providedTitle ?? m.transcript_couldnt_reconnect_to_this_session({}, { locale });
  const retryLabel = providedRetryLabel ?? m.transcript_try_again({}, { locale });

  const normalizedMissingProvider = missingProvider?.trim() ?? "";
  const normalizedAgentName = agentName?.trim() ?? "";
  const hasProviderDetail = normalizedMissingProvider.length > 0;

  const handleEscape = useEffectEvent((event: KeyboardEvent) => {
    if (event.key !== "Escape" || event.defaultPrevented) return;
    onDismiss();
  });

  useEffect(() => {
    document.addEventListener("keydown", handleEscape);
    return () => document.removeEventListener("keydown", handleEscape);
  }, []);

  return (
    <Alert
      aria-live="assertive"
      className="my-3 w-full"
      data-agent={normalizedAgentName || undefined}
      data-session-id={sessionId}
      data-testid="session-resume-failure"
      role="alert"
      variant="destructive"
    >
      <TriangleAlert aria-hidden="true" className="size-3.5" />
      <AlertTitle data-testid="session-resume-failure-title">{title}</AlertTitle>
      <AlertDescription data-testid="session-resume-failure-message">
        {hasProviderDetail
          ? m.transcript_this_session_used_normalized_missing_provider_which_isnt(
              { normalized_missing_provider: normalizedMissingProvider },
              { locale }
            )
          : message}
      </AlertDescription>
      <AlertActions>
        <Button
          data-testid="session-resume-failure-retry"
          disabled={isRetrying}
          onClick={onRetry}
          size="sm"
          type="button"
          variant="neutral"
        >
          {isRetrying ? (
            <Spinner className="size-3" />
          ) : (
            <RefreshCw aria-hidden="true" className="size-3" />
          )}
          {retryLabel}
        </Button>
        {showDismiss ? (
          <Button
            data-testid="session-resume-failure-dismiss"
            onClick={onDismiss}
            size="sm"
            type="button"
            variant="ghost"
          >
            <X aria-hidden="true" className="size-3" />
            {m.transcript_dismiss({}, { locale })}
          </Button>
        ) : null}
      </AlertActions>
    </Alert>
  );
}
