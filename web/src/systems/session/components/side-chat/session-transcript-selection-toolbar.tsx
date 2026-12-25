import * as sideMessages from "@compozy/i18n/messages/composer_states";
import { useLocale } from "@compozy/i18n/react";
import { type RefObject, useLayoutEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";

import { Button } from "@compozy/ui";
import { MessagesSquare } from "@compozy/ui/icons";

import { useTranscriptSelection } from "../../hooks/use-transcript-selection";
import { sideChatQuote } from "../../lib/session-side";

/** The toolbar's height plus its gap above the selection. */
const OFFSET_PX = 40;
/** The toolbar's least distance from the viewport's leading and trailing edges. */
const EDGE_PX = 8;

/**
 * "Ask in side chat" over a text selection in the main transcript (`_uiux.md` S6): it opens a new
 * side chat draft that starts with the selection as a Markdown quote. Absent while `enabled` is
 * false (an archived or ineligible session, a viewer) and inside the side chat panel. It renders
 * into the document body: the selection rect is in viewport coordinates, and the desk's `contain`
 * would otherwise make its fixed offsets relative to the desk and clip it.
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
  const locale = useLocale();

  const selection = useTranscriptSelection(hostRef, enabled);
  const toolbarRef = useRef<HTMLDivElement>(null);
  const [maxLeft, setMaxLeft] = useState(Number.POSITIVE_INFINITY);
  // Measured before paint: a selection near the trailing edge keeps the whole toolbar on screen.
  useLayoutEffect(() => {
    const node = toolbarRef.current;
    if (!node) return;
    setMaxLeft(node.ownerDocument.documentElement.clientWidth - node.offsetWidth - EDGE_PX);
  }, [selection]);
  if (!selection) return null;
  const { rect } = selection;
  const top = rect.top >= OFFSET_PX ? rect.top - OFFSET_PX : rect.bottom + EDGE_PX;
  // The leading inset wins when the viewport is narrower than the toolbar.
  const left = Math.max(EDGE_PX, Math.min(rect.left, maxLeft));
  return createPortal(
    <div
      aria-label={sideMessages.composer_states_side_ask_in_side_chat({}, { locale })}
      className="fixed z-50 inline-flex items-center gap-1 rounded-md border border-line bg-popover px-1.5 py-1 shadow-pop"
      data-testid="main-selection-ask-toolbar"
      ref={toolbarRef}
      role="toolbar"
      style={{ top, left }}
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
        {sideMessages.composer_states_side_ask_in_side_chat({}, { locale })}
      </Button>
    </div>,
    document.body
  );
}
