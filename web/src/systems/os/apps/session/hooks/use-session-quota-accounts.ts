import { useQuery } from "@tanstack/react-query";

import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import { providerUsageOptions, type ProviderUsageEnvelope } from "@/systems/provider-usage";
import type { SessionPayload, SessionQuotaAccounts } from "@/systems/session";

/** The accounts of one provider. A count needs each account at its limit, or the words are false. */
export function quotaAccountsOf(
  envelope: ProviderUsageEnvelope | undefined,
  providerId: string
): SessionQuotaAccounts {
  const target = envelope?.targets.find(({ provider_id }) => provider_id === providerId);
  const provider = target?.provider_name || providerId;
  const accounts = target?.pool?.state === "waiting" ? (target.accounts ?? []) : [];
  const allWait = accounts.length > 0 && accounts.every(({ state }) => state === "waiting");
  return { provider, count: allWait ? accounts.length : null };
}

/**
 * The provider of a waiting session as Usage knows it. Usage describes only this computer, so a
 * session of another computer has no count.
 */
export function useSessionQuotaAccounts(
  session: SessionPayload,
  providerId: string,
  computerId: ComputerId | undefined
): SessionQuotaAccounts {
  const { data } = useQuery({
    ...providerUsageOptions(session.profile_name),
    enabled: !isRemoteComputerId(computerId),
  });
  return quotaAccountsOf(data, providerId);
}
