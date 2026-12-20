import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_management";
import type { SessionPayload } from "../types";

/**
 * Why the daemon would refuse moving this session to another profile, as far as
 * the row knows; `null` when the move can be tried. The daemon still decides:
 * a worktree with uncommitted changes is only known there.
 */
export function sessionProfileMoveRefusal(
  session: SessionPayload,
  locale: Locale = getLocale()
): string | null {
  if (session.state !== "stopped")
    return m.session_management_stop_this_session_before_moving_it({}, { locale });
  if ((session.children?.total ?? 0) > 0) {
    return m.session_management_this_session_has_child_sessions_make_them_top({}, { locale });
  }
  return null;
}
