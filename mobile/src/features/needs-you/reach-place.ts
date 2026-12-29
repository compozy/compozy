import type { ReachPlace } from "@compozy/client-core";
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_needs_you";

/** The selector that the computer sends for the User scope. */
const USER_SCOPE = "@user";

/**
 * The place of a reach question in plain words. The phone does not read the projects of a
 * computer, so a place without fixed words keeps the ID that the computer sent.
 */
export function reachPlaceName(place: ReachPlace, locale: Locale): string {
  const { computerId, profileId, sessionId, workspaceId } = place;
  const parts = [
    place.allProjects && m.mobile_needs_you_reach_all_projects({}, { locale }),
    computerId && m.mobile_needs_you_reach_computer({ computer: computerId }, { locale }),
    profileId && m.mobile_needs_you_reach_profile({ profile: profileId }, { locale }),
    sessionId && m.mobile_needs_you_reach_session({ session: sessionId }, { locale }),
    workspaceId &&
      (workspaceId === USER_SCOPE
        ? m.mobile_needs_you_reach_user_scope({}, { locale })
        : m.mobile_needs_you_reach_project({ project: workspaceId }, { locale })),
  ].filter(Boolean);
  return parts.join(" · ") || place.label;
}
