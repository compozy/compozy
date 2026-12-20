import { type Locale, getLocale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";
import { useQuery, type UseQueryResult } from "@tanstack/react-query";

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

function targetPreflightState(
  preflight: SessionMovePreflightResponse | undefined,
  targetId: string | null,
  profileId: string | null,
  targeted: UseQueryResult<SessionMovePreflightResponse>,
  locale: Locale = getLocale()
) {
  if (profileId === null) {
    return {
      response: preflight,
      pending: false,
      ready: true,
      refetch: () => Promise.resolve(undefined),
      error: null,
    };
  }
  return {
    response: withTargetPreflight(preflight, targeted.data, targetId, locale),
    pending: targeted.isPending,
    ready: !targeted.isFetching && targetPreflightMatches(targeted.data, targetId, profileId),
    refetch: targeted.refetch,
    error: targeted.error instanceof Error ? targeted.error.message : null,
  };
}

export interface UseSessionMoveTargetProfileInput {
  enabled: boolean;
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
  const locale = useLocale();

  const { sourceComputer, sessionId, preflight, targetId } = input;
  const [chosen, setChosen] = useState<{ targetId: string; profileId: string } | null>(null);
  const resolved = preflightTargetProfile(preflight, targetId);
  const profileId =
    chosen !== null && chosen.targetId === targetId && chosen.profileId !== resolved?.id
      ? chosen.profileId
      : null;
  const profiles = useQuery(
    profilesListOptions(
      input.enabled && targetId !== null,
      targetId !== null ? input.scope(targetId) : undefined
    )
  );
  const targeted = useQuery(
    sessionMoveTargetPreflightOptions(
      sourceComputer,
      sessionId,
      targetId ?? "",
      profileId ?? "",
      input.enabled && profileId !== null && !preflight?.refusal
    )
  );
  const read = targetPreflightState(preflight, targetId, profileId, targeted, locale);
  const options = profiles.data
    ? activeProfiles(profiles.data).map(profile => ({ id: profile.id, name: profile.name }))
    : undefined;
  const reviewed = targeted.data ? preflightTargetProfile(read.response, targetId) : null;
  const selected = profileId === null ? resolved : chosenProfile(profileId, reviewed, options);
  const choice = sessionMoveProfileChoice(selected, options, next => {
    if (targetId !== null) setChosen({ targetId, profileId: next });
  });
  return { ...read, choice, fetching: profileId !== null && targeted.isFetching };
}
