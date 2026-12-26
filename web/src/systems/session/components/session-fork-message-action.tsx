import * as m from "@compozy/i18n/messages/transcript";
import { useLocale } from "@compozy/i18n/react";
import { GitFork } from "@compozy/ui/icons";

import { Button, Tooltip, TooltipContent, TooltipTrigger } from "@compozy/ui";

import { useSessionForkMessageAction } from "../hooks/use-session-fork-message-action";

/**
 * Rewind's twin on a user message: same row, size and gates, opposite
 * consequence — it starts a second session through this turn and leaves this
 * one alone. Absent where rewind is absent; disabled while the thread moves.
 */
export function SessionForkMessageAction() {
  const locale = useLocale();

  const action = useSessionForkMessageAction();

  if (!action.available) {
    return null;
  }

  const label = m.transcript_fork_from_here({}, { locale });
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <Button
            aria-label={label}
            data-testid="user-message-fork"
            disabled={action.busy}
            onClick={action.trigger}
            size="icon-xs"
            type="button"
            variant="quiet"
          />
        }
      >
        <GitFork aria-hidden="true" />
      </TooltipTrigger>
      <TooltipContent>{label}</TooltipContent>
    </Tooltip>
  );
}
