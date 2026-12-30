import * as transcriptMessages from "@compozy/i18n/messages/transcript_messages";
import { useLocale } from "@compozy/i18n/react";

import { Button, cn } from "@compozy/ui";

import { useQuestionnaireTalk } from "@/systems/session/components/hooks/use-questionnaire-talk";

export interface QuestionnaireTalkButtonProps {
  requestId: string;
  className?: string;
}

/** Quiet action that opens the messages drawer at the first agent message that started this turn. */
export function QuestionnaireTalkButton({ requestId, className }: QuestionnaireTalkButtonProps) {
  const locale = useLocale();
  const talk = useQuestionnaireTalk(requestId);
  if (!talk) return null;
  return (
    <Button
      className={cn("shrink-0", className)}
      data-testid="clarification-see-the-talk"
      onClick={talk.open}
      size="sm"
      variant="quiet"
    >
      {transcriptMessages.transcript_messages_agent_see_the_talk({}, { locale })}
    </Button>
  );
}
