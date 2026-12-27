import { useQueries, useQuery } from "@tanstack/react-query";

import type { ComputerId } from "@/lib/computer-scope";
import { runtimeIdentityOptions, type RuntimeIdentityPayload } from "@/systems/status";

const CREDENTIALS_CAPABILITY = "credentials.v1";

function hasCredentials(identity: RuntimeIdentityPayload | undefined): boolean {
  return identity?.capabilities?.includes(CREDENTIALS_CAPABILITY) ?? false;
}

/** True when this computer has the feature. Without it, the app shows nothing and reads nothing. */
export function useCredentialSupport(computerId: ComputerId, enabled = true): boolean {
  const { data } = useQuery(runtimeIdentityOptions(enabled, computerId));
  return hasCredentials(data);
}

/** The computers of the list that have the feature. */
export function useSupportedComputers(computerIds: readonly ComputerId[]): ComputerId[] {
  const identities = useQueries({
    queries: computerIds.map(computerId => runtimeIdentityOptions(true, computerId)),
  });
  return computerIds.filter((_computerId, index) => hasCredentials(identities[index]?.data));
}
