import * as m from "@compozy/i18n/messages/session_dialogs";
import { useLocale } from "@compozy/i18n/react";
import { Pencil } from "@compozy/ui/icons";

import { Button } from "@compozy/ui";
import { useSessionRewindMessageAction } from "../hooks/use-session-rewind-message-action";

/**
 * A session-only action. It is rendered only for a user message that is
 * present in the daemon-owned transcript cache, never for an optimistic tail.
 */
export function SessionRewindMessageAction() {
  const locale = useLocale();

  const action = useSessionRewindMessageAction();

  if (!action.available) {
    return null;
  }

  return (
    <Button
      aria-label={m.session_dialogs_edit_message({}, { locale })}
      data-testid="user-message-rewind"
      disabled={action.busy}
      onClick={action.trigger}
      size="xs"
      type="button"
      variant="quiet"
    >
      <Pencil aria-hidden="true" />
      {m.session_dialogs_edit_message({}, { locale })}
    </Button>
  );
}
