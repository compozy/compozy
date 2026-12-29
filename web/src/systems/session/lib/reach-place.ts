import {
  isReachRequest,
  pendingInteractionPermission,
  reachQuestion,
  type PendingInteraction,
  type ReachPlace,
} from "@compozy/client-core";
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/transcript_cards";

/** The selector that the daemon sends for the User scope. */
const USER_SCOPE_SELECTOR = "@user";

/** The names that this client knows for the IDs of a place. */
export interface ReachPlaceNames {
  computer?: string;
  profile?: string;
  project?: string;
}

/** The place in plain words. A name of this client comes first, then the name of the daemon. */
export function reachPlaceWords(place: ReachPlace, names: ReachPlaceNames, locale: Locale): string {
  const { computerId, profileId, sessionId, workspaceId } = place;
  const parts: string[] = [];
  if (place.allProjects) parts.push(m.transcript_cards_reach_all_projects({}, { locale }));
  if (computerId) parts.push(names.computer || place.computerName || computerId);
  if (profileId) {
    const profile = names.profile ?? profileId;
    parts.push(m.transcript_cards_reach_profile({ profile }, { locale }));
  }
  if (sessionId) {
    const session = place.sessionTitle ?? sessionId;
    parts.push(m.transcript_cards_reach_session({ session }, { locale }));
  }
  if (workspaceId === USER_SCOPE_SELECTOR) {
    parts.push(m.transcript_cards_reach_user_scope({}, { locale }));
  } else if (workspaceId) {
    parts.push(names.project || place.workspaceName || workspaceId);
  }
  return parts.join(" · ") || place.label;
}

/**
 * The reach question of a pending row in one line, with the names of the daemon instead of its IDs.
 * Null for every other row, and for a row of an older computer, whose title is all that it has.
 */
export function pendingReachTitle(ask: PendingInteraction, locale: Locale): string | null {
  if (!isReachRequest({ supportedDecisions: ask.decisions })) return null;
  const reach = reachQuestion(pendingInteractionPermission(ask));
  if (!reach?.agent) return null;
  const place = reachPlaceWords(reach.place, {}, locale);
  return m.transcript_cards_reach_title({ agent: reach.agent, place }, { locale });
}
