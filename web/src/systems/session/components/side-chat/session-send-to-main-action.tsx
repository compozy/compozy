import * as sideMessages from "@compozy/i18n/messages/composer_states";
import { useLocale } from "@compozy/i18n/react";
import { use, useRef } from "react";

import { Button, toast } from "@compozy/ui";
import { CornerUpLeft } from "@compozy/ui/icons";

import { SessionSideSendToMainContext } from "../../contexts/session-side-send-to-main-context";

/** The text selected inside `message`, else null. */
function selectedText(message: Element | null): string | null {
  const selection = message?.ownerDocument.getSelection();
  if (!message || !selection || selection.isCollapsed) return null;
  const { anchorNode, focusNode } = selection;
  if (!anchorNode || !focusNode || !message.contains(anchorNode) || !message.contains(focusNode)) {
    return null;
  }
  const text = selection.toString().trim();
  return text === "" ? null : text;
}

/**
 * A side chat reply's "Send to main" (`_uiux.md` S7): adds the selected part of the reply, or the
 * whole reply, to the main composer and focuses it. It never sends. Absent outside a side chat.
 */
export function SessionSendToMainAction({ text }: { text: string }) {
  const locale = useLocale();

  const send = use(SessionSideSendToMainContext);
  const button = useRef<HTMLButtonElement>(null);
  if (!send || text.trim() === "") return null;
  return (
    <Button
      className="text-muted-foreground hover:text-fg"
      data-testid="side-chat-send-to-main"
      // Keep a selection in the reply: a press would collapse it before the click lands.
      onMouseDown={event => event.preventDefault()}
      onClick={() => {
        const message = button.current?.closest("[data-testid='assistant-message']") ?? null;
        send(selectedText(message) ?? text);
        toast.success(sideMessages.composer_states_side_added_to_main({}, { locale }));
      }}
      ref={button}
      size="xs"
      type="button"
      variant="quiet"
    >
      <CornerUpLeft aria-hidden="true" data-icon="inline-start" />
      {sideMessages.composer_states_side_send_to_main({}, { locale })}
    </Button>
  );
}
