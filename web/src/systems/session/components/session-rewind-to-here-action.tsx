import * as m from "@compozy/i18n/messages/session_dialogs";
import { useLocale } from "@compozy/i18n/react";
import { RotateCcw } from "@compozy/ui/icons";

import { Button } from "@compozy/ui";

import { useSessionRewindToHereAction } from "../hooks/use-session-rewind-to-here-action";

/**
 * Direct checkpoint rewind action on a durable user message (`_uiux.md` S1).
 * Rendered alongside "Fork from here" and "Edit message", including on
 * attachment-only user messages where Edit message is omitted.
 */
export function SessionRewindToHereAction() {
  const locale = useLocale();

  const action = useSessionRewindToHereAction();

  if (!action.available) {
    return null;
  }

  return (
    <Button
      aria-label={m.session_dialogs_rewind_to_here({}, { locale })}
      data-testid="user-message-rewind-to-here"
      disabled={action.busy}
      onClick={action.trigger}
      size="xs"
      type="button"
      variant="quiet"
    >
      <RotateCcw aria-hidden="true" />
      {m.session_dialogs_rewind_to_here({}, { locale })}
    </Button>
  );
}
