import { RotateCcw } from "@compozy/ui/icons";

import { Button } from "@compozy/ui";

import { useSessionRewindToHereAction } from "../hooks/use-session-rewind-to-here-action";

/**
 * Direct checkpoint rewind action on a durable user message (`_uiux.md` S1).
 * Rendered alongside "Fork from here" and "Edit message", including on
 * attachment-only user messages where Edit message is omitted.
 */
export function SessionRewindToHereAction() {
  const action = useSessionRewindToHereAction();

  if (!action.available) {
    return null;
  }

  return (
    <Button
      aria-label="Rewind to here"
      data-testid="user-message-rewind-to-here"
      disabled={action.busy}
      onClick={action.trigger}
      size="xs"
      type="button"
      variant="quiet"
    >
      <RotateCcw aria-hidden="true" />
      Rewind to here
    </Button>
  );
}
