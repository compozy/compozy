import { type RefObject } from "react";

import { Button } from "@compozy/ui";
import { MessagesSquare } from "@compozy/ui/icons";

import { useTranscriptSelection } from "../../hooks/use-transcript-selection";
import { SIDE_CHAT_COPY, sideChatQuote } from "../../lib/session-side";

/** The toolbar's height plus its gap above the selection. */
const OFFSET_PX = 40;

/**
 * "Ask in side chat" over a text selection in the main transcript (`_uiux.md` S6): it opens a new
 * side chat draft that starts with the selection as a Markdown quote. Absent while `enabled` is
 * false (an archived or ineligible session, a viewer) and inside the side chat panel.
 */
export function SessionTranscriptSelectionToolbar({
  hostRef,
  enabled,
  onAsk,
}: {
  /** The main pane: only its transcripts count. */
  hostRef: RefObject<HTMLElement | null>;
  enabled: boolean;
  /** Receives the quote, already formatted and truncated. */
  onAsk: (quote: string) => void;
}) {
  const selection = useTranscriptSelection(hostRef, enabled);
  if (!selection) return null;
  const { rect } = selection;
  const top = rect.top >= OFFSET_PX ? rect.top - OFFSET_PX : rect.bottom + 8;
  return (
    <div
      aria-label={SIDE_CHAT_COPY.askInSideChat}
      className="fixed z-50 inline-flex items-center gap-1 rounded-md border border-line bg-popover px-1.5 py-1 shadow-pop"
      data-testid="main-selection-ask-toolbar"
      role="toolbar"
      style={{ top, left: Math.max(8, rect.left) }}
    >
      <Button
        data-testid="ask-in-side-chat-button"
        // Keep the selection: a press would collapse it before the click lands.
        onMouseDown={event => event.preventDefault()}
        onClick={() => {
          onAsk(sideChatQuote(selection.text));
          hostRef.current?.ownerDocument.getSelection()?.removeAllRanges();
        }}
        size="xs"
        type="button"
        variant="quiet"
      >
        <MessagesSquare aria-hidden="true" data-icon="inline-start" />
        {SIDE_CHAT_COPY.askInSideChat}
      </Button>
    </div>
  );
}
