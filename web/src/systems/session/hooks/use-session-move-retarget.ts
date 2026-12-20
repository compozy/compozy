import * as m from "@compozy/i18n/messages/session_actions";
import { useLocale } from "@compozy/i18n/react";
import { useQueryClient } from "@tanstack/react-query";

import { toast } from "@compozy/ui";
import type { ComputerId } from "@/lib/computer-scope";

import { sessionScopedDetailOptions } from "../lib/query-options";
import { withSessionComputer } from "../lib/session-row-ref";
import type { SessionPayload } from "../types";

/**
 * The window that started the move follows the session to its new computer (`_uiux.md` S8). When
 * this client cannot read the new copy, the window stays on the read-only copy, whose banner
 * still offers "Open on {B}".
 */
export function useSessionMoveRetarget(openInThisWindow?: (session: SessionPayload) => void) {
  const locale = useLocale();

  const queryClient = useQueryClient();
  return async (moved: { computerId: ComputerId; sessionId: string }): Promise<boolean> => {
    if (!openInThisWindow || moved.sessionId === "") return false;
    try {
      const session = await queryClient.fetchQuery(
        sessionScopedDetailOptions(
          moved.sessionId,
          { all_profiles: true },
          { computerId: moved.computerId, liveTail: false }
        )
      );
      openInThisWindow(withSessionComputer(session, moved.computerId));
      return true;
    } catch {
      toast.info(m.session_actions_the_session_moved_open_it_from_the_banner({}, { locale }));
      return false;
    }
  };
}
