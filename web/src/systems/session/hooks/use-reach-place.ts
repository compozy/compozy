import type { ReachPlace } from "@compozy/client-core";
import * as m from "@compozy/i18n/messages/transcript_cards";
import { useLocale } from "@compozy/i18n/react";

import { LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";
import { useComputers } from "@/systems/computers";
import { useProfiles } from "@/systems/profiles";
import { USER_SCOPE_SELECTOR, useWorkspaces } from "@/systems/workspace";

/**
 * The name of the place in a reach question. The daemon sends IDs, and this client knows the
 * names. An ID that it does not know stays an ID, so the operator never approves an unnamed
 * place. Null without a place, and then nothing is read.
 */
export function useReachPlace(
  place: ReachPlace | null,
  /** The computer of the session that asks. */
  computerId: ComputerId
): string | null {
  const locale = useLocale();
  const owner = place?.computerId ?? computerId;
  const isUserScope = place?.workspaceId === USER_SCOPE_SELECTOR;
  const { computers, local } = useComputers({
    enabled: Boolean(place?.computerId),
    passive: true,
  });
  const profiles = useProfiles(Boolean(place?.profileId), owner);
  const workspaces = useWorkspaces({
    enabled: Boolean(place?.workspaceId) && !isUserScope,
    computerId: owner,
  });
  if (!place) return null;

  const parts: string[] = [];
  if (place.allProjects) parts.push(m.transcript_cards_reach_all_projects({}, { locale }));
  if (place.computerId) {
    const name =
      place.computerId === LOCAL_COMPUTER_ID
        ? local?.name
        : computers.find(computer => computer.id === place.computerId)?.name;
    parts.push(name || place.computerId);
  }
  if (place.profileId) {
    const profile =
      profiles.data?.find(item => item.id === place.profileId)?.name ?? place.profileId;
    parts.push(m.transcript_cards_reach_profile({ profile }, { locale }));
  }
  if (place.sessionId) {
    parts.push(m.transcript_cards_reach_session({ session: place.sessionId }, { locale }));
  }
  if (place.workspaceId) {
    parts.push(
      isUserScope
        ? m.transcript_cards_reach_user_scope({}, { locale })
        : workspaces.data?.find(item => item.id === place.workspaceId)?.name || place.workspaceId
    );
  }
  return parts.join(" · ") || place.label;
}
