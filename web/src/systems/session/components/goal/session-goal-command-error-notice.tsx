import { useLocale } from "@compozy/i18n/react";
import { Alert, AlertDescription } from "@compozy/ui";
import { CircleAlert } from "@compozy/ui/icons";

import { useSessionGoalFeedback } from "@/systems/session/hooks/use-session-store";
import { describeGoalCommandFailure } from "@/systems/session/lib/session-goal-chat-transport";

export function SessionGoalCommandErrorNotice({ sessionId }: { sessionId: string }) {
  const locale = useLocale();

  const feedback = useSessionGoalFeedback(sessionId);
  const result = feedback?.result;
  const visible = feedback?.errorVisible === true;
  const guidance =
    visible && result?.outcome === "error"
      ? describeGoalCommandFailure(result.reason_code, locale)
      : null;

  if (!guidance) {
    return null;
  }

  return (
    <Alert variant="destructive" data-testid="session-goal-command-error">
      <CircleAlert />
      <AlertDescription>{guidance}</AlertDescription>
    </Alert>
  );
}
