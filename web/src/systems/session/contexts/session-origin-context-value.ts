import { createContext } from "react";

import type { SessionInheritedView } from "../lib/session-inherited-transcript";
import type { SessionOriginView } from "../lib/session-origin";

/**
 * The origin of the session a transcript renders, for the divider before its
 * first own message. Provided by the session window; absent for roots and for
 * surfaces that render a transcript without its session.
 */
export interface SessionOriginContextValue {
  /** Null for a moved copy: the move divider in the transcript says where it came from. */
  origin: SessionOriginView | null;
  onOpenSource?: (sessionId: string) => void;
  /** The collapsed inherited conversation above the divider; absent when nothing was carried. */
  inherited?: SessionInheritedView | null;
}

export const SessionOriginContext = createContext<SessionOriginContextValue | null>(null);
