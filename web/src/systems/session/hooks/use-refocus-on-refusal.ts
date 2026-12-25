import { type RefObject, useEffect, useRef } from "react";

import type { SessionSideDraft } from "../contexts/session-side-panel-state";

/**
 * A refused open gives the draft back to edit (`opening` ends with no request kept). Send took
 * focus on the way, so focus returns to the question while it is still in this composer.
 */
export function useRefocusOnRefusal(
  draft: SessionSideDraft,
  sending: boolean,
  rootRef: RefObject<HTMLDivElement | null>,
  questionRef: RefObject<HTMLTextAreaElement | null>
) {
  const wasSending = useRef(sending);
  useEffect(() => {
    const refused = wasSending.current && !sending && draft.opening === null;
    wasSending.current = sending;
    const root = rootRef.current;
    if (!refused || !root) return;
    const active = root.ownerDocument.activeElement;
    if (active === null || active === root.ownerDocument.body || root.contains(active)) {
      questionRef.current?.focus();
    }
  }, [draft.opening, sending, rootRef, questionRef]);
}
