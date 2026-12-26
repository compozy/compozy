import { useQuery } from "@tanstack/react-query";

import type { ComputerId } from "@/lib/computer-scope";
import { runtimeIdentityOptions } from "@/systems/status";

const CREDENTIALS_CAPABILITY = "credentials.v1";

/** True when this computer has the feature. Without it, the app shows nothing and reads nothing. */
export function useCredentialSupport(computerId: ComputerId, enabled = true): boolean {
  const { data } = useQuery(runtimeIdentityOptions(enabled, computerId));
  return data?.capabilities?.includes(CREDENTIALS_CAPABILITY) ?? false;
}
