import { useState } from "react";

import {
  sessionTerminalInputIsOpen,
  type SessionTerminalInput,
} from "../lib/session-terminal-input";
import { useSessionTerminalInputFocusRequest } from "./use-session-terminal-input-focus";

/** Two questions fit above the composer. More fold behind the first one. */
const UNFOLDED_LIMIT = 2;

/** Which terminal requests are on screen, and whether the others fold behind the first one. */
export function useSessionTerminalInputFold(
  items: readonly SessionTerminalInput[],
  sessionId: string
) {
  const [unfolded, setUnfolded] = useState(false);
  const jump = useSessionTerminalInputFocusRequest(sessionId);
  const open = items.filter(sessionTerminalInputIsOpen);
  const first = open[0]?.request.id;
  const folds = open.length > UNFOLDED_LIMIT;
  const [openCount, setOpenCount] = useState(open.length);
  // A jump to a folded card unfolds the list, so the card exists to take the caret.
  const jumpsToFolded = open.slice(1).some(({ request }) => request.id === jump?.requestId);
  // The person can type in either of two cards, so a third request must not take one away.
  const joinsOpenCards = openCount === UNFOLDED_LIMIT;
  if (openCount !== open.length) setOpenCount(open.length);
  if (folds && !unfolded && (jumpsToFolded || joinsOpenCards)) setUnfolded(true);
  if (!folds && unfolded) setUnfolded(false);
  const hidesOthers = folds && !unfolded;
  return {
    first,
    folds,
    unfolded,
    hiddenCount: open.length - 1,
    toggle: () => setUnfolded(value => !value),
    visible: hidesOthers
      ? items.filter(item => !sessionTerminalInputIsOpen(item) || item.request.id === first)
      : items,
  };
}
