import * as m from "@compozy/i18n/messages/transcript";
import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { sessionRowKeyFor } from "../../lib/session-row-ref";
import { sessionStore } from "../../stores/session-store";
import { useLocale } from "@compozy/i18n/react";
import { Alert, AlertDescription, AlertAction, Button } from "@compozy/ui";
import { CircleAlert, X } from "@compozy/ui/icons";

import { useSessionGoalFeedback } from "@/systems/session/hooks/use-session-store";
import { goalCommandFailureMessage } from "@/systems/session/lib/session-goal-chat-transport";

export function SessionGoalCommandErrorNotice({ sessionId }: { sessionId: string }) {
  const locale = useLocale();
  const key = sessionRowKeyFor({ id: sessionId, computerId: useCurrentComputerId() });

  const feedback = useSessionGoalFeedback(sessionId);
  const result = feedback?.result;
  const visible = feedback?.errorVisible === true;
  const guidance =
    visible && result?.outcome === "error"
      ? goalCommandFailureMessage(result.reason_code, locale)
      : null;

  if (!guidance) {
    return null;
  }

  return (
    <Alert variant="destructive" data-testid="session-goal-command-error">
      <CircleAlert />
      <AlertDescription>{guidance}</AlertDescription>
      <AlertAction>
        <Button
          variant="quiet"
          size="icon-xs"
          type="button"
          aria-label={m.transcript_dismiss({}, { locale })}
          title={m.transcript_dismiss({}, { locale })}
          onClick={() => sessionStore.trigger.goalErrorAcknowledged({ sessionId: key })}
        >
          <X aria-hidden />
        </Button>
      </AlertAction>
    </Alert>
  );
}
