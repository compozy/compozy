import type { ReachPlace } from "@compozy/client-core";
import { useLocale } from "@compozy/i18n/react";

import { LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";
import { useComputers } from "@/systems/computers";
import { useProfiles } from "@/systems/profiles";
import { USER_SCOPE_SELECTOR, useWorkspaces } from "@/systems/workspace";

import { reachPlaceWords, type ReachPlaceNames } from "../lib/reach-place";

/** Each read starts only when the place has its ID. */
function useReachPlaceNames(place: ReachPlace | null, computerId: ComputerId): ReachPlaceNames {
  const owner = place?.computerId ?? computerId;
  const { computers, local } = useComputers({
    enabled: Boolean(place?.computerId),
    passive: true,
  });
  const profiles = useProfiles(Boolean(place?.profileId), owner);
  const workspaces = useWorkspaces({
    enabled: Boolean(place?.workspaceId) && place?.workspaceId !== USER_SCOPE_SELECTOR,
    computerId: owner,
  });
  const machine =
    place?.computerId === LOCAL_COMPUTER_ID
      ? local
      : computers.find(({ id }) => id === place?.computerId);
  return {
    computer: machine?.name,
    profile: profiles.data?.find(({ id }) => id === place?.profileId)?.name,
    project: workspaces.data?.find(({ id }) => id === place?.workspaceId)?.name,
  };
}

/**
 * The name of the place in a reach question. The daemon sends IDs and the names that it knows. An
 * ID without a name stays an ID, so the operator never approves an unnamed place. Null without a
 * place, and then nothing is read.
 */
export function useReachPlace(
  place: ReachPlace | null,
  /** The computer of the session that asks. */
  computerId: ComputerId
): string | null {
  const locale = useLocale();
  const names = useReachPlaceNames(place, computerId);
  return place ? reachPlaceWords(place, names, locale) : null;
}
