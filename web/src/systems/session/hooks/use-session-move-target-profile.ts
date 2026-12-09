import { useState } from "react";
import { useQuery } from "@tanstack/react-query";

import type { ComputerId } from "@/lib/computer-scope";
import { activeProfiles, profilesListOptions } from "@/systems/profiles";

import type { SessionMovePreflightResponse } from "../adapters/session-move-api";
import {
  preflightTargetProfile,
  sessionMoveProfileChoice,
  targetPreflightMatches,
  withTargetPreflight,
} from "../lib/session-move-preflight-view";
import { sessionMoveTargetPreflightOptions } from "../lib/session-move-query-options";
import type { SessionMoveProfileOption } from "../lib/session-move-view";

/** The chosen profile as its own preflight resolved it, else as the target's list names it. */
function chosenProfile(
  profileId: string,
  reviewed: SessionMoveProfileOption | null,
  options: readonly SessionMoveProfileOption[] | undefined
): SessionMoveProfileOption {
  return (
    reviewed ??
    options?.find(option => option.id === profileId) ?? { id: profileId, name: profileId }
  );
}

export interface UseSessionMoveTargetProfileInput {
  sourceComputer: ComputerId;
  sessionId: string;
  /** The session-wide preflight over every computer. */
  preflight: SessionMovePreflightResponse | undefined;
  /** The chosen computer's account id, or null when none is chosen. */
  targetId: string | null;
  /** A computer id from the move wire, as this client scopes it. */
  scope: (computerId: string) => ComputerId;
}

/**
 * The target profile of a move (C3). It lists the chosen computer's profiles through that
 * computer's client, preflights the chosen computer again for a profile the operator picks, and
 * returns the preflight the start request must use: its `target.profile` is the profile id sent.
 */
export function useSessionMoveTargetProfile(input: UseSessionMoveTargetProfileInput) {
  const { sourceComputer, sessionId, preflight, targetId } = input;
  const [chosen, setChosen] = useState<{ targetId: string; profileId: string } | null>(null);
  const resolved = preflightTargetProfile(preflight, targetId);
  const profileId =
    chosen !== null && chosen.targetId === targetId && chosen.profileId !== resolved?.id
      ? chosen.profileId
      : null;
  const profiles = useQuery(
    profilesListOptions(targetId !== null, targetId !== null ? input.scope(targetId) : undefined)
  );
  const targeted = useQuery(
    sessionMoveTargetPreflightOptions(
      sourceComputer,
      sessionId,
      targetId ?? "",
      profileId ?? "",
      profileId !== null
    )
  );
  const response =
    profileId !== null ? withTargetPreflight(preflight, targeted.data, targetId) : preflight;
  const options = profiles.data
    ? activeProfiles(profiles.data).map(profile => ({ id: profile.id, name: profile.name }))
    : undefined;
  const reviewed = targeted.data ? preflightTargetProfile(response, targetId) : null;
  const selected = profileId === null ? resolved : chosenProfile(profileId, reviewed, options);
  const choice = sessionMoveProfileChoice(selected, options, next => {
    if (targetId !== null) setChosen({ targetId, profileId: next });
  });
  return {
    /** The preflight that the dialog shows and the start request reads. */
    response,
    /** The chosen profile's preflight is still reading: the target row shows as loading. */
    pending: profileId !== null && targeted.isPending,
    /**
     * The start request may use `response`: no profile was chosen, or the chosen profile's own
     * read answers for this computer and this profile. A refusal or a read still running is not.
     */
    ready:
      profileId === null ||
      (!targeted.isFetching && targetPreflightMatches(targeted.data, targetId, profileId)),
    /** Rereads the chosen profile's preflight, when one is chosen (a stale release preview). */
    refetch: (): Promise<unknown> =>
      profileId !== null ? targeted.refetch() : Promise.resolve(undefined),
    error: profileId !== null && targeted.error instanceof Error ? targeted.error.message : null,
    choice,
  };
}
