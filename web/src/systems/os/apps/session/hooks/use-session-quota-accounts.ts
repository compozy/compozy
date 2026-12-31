import { useQuery } from "@tanstack/react-query";

import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import { providerUsageOptions, type ProviderUsageEnvelope } from "@/systems/provider-usage";
import { providerListOptions, type ProviderListResponse } from "@/systems/providers";
import type { SessionPayload, SessionQuotaAccounts } from "@/systems/session";

/** The name of a provider in the catalog; `null` while the catalog does not have the provider. */
function catalogName(catalog: ProviderListResponse | undefined, providerId: string): string | null {
  const entry = catalog?.providers.find(({ name }) => name === providerId);
  return entry ? entry.display_name?.trim() || entry.name : null;
}

/** The accounts of one provider. A count needs each account at its limit, or the words are false. */
function quotaAccountsOf(
  envelope: ProviderUsageEnvelope | undefined,
  catalog: ProviderListResponse | undefined,
  providerId: string
): SessionQuotaAccounts {
  const target = envelope?.targets.find(({ provider_id }) => provider_id === providerId);
  const provider = target?.provider_name || catalogName(catalog, providerId);
  const accounts = target?.pool?.state === "waiting" ? (target.accounts ?? []) : [];
  const allWait = accounts.length > 0 && accounts.every(({ state }) => state === "waiting");
  return { provider, count: allWait ? accounts.length : null };
}

/**
 * The provider of a waiting session, and its accounts as Usage knows them. Usage describes only
 * this computer, so a session of another computer has no count. The provider catalog of the
 * session's computer gives the name when Usage does not.
 */
export function useSessionQuotaAccounts(
  session: SessionPayload,
  providerId: string,
  computerId: ComputerId | undefined
): SessionQuotaAccounts {
  const usage = useQuery({
    ...providerUsageOptions(session.profile_name),
    enabled: !isRemoteComputerId(computerId),
  });
  const catalog = useQuery(providerListOptions({ computerId }));
  return quotaAccountsOf(usage.data, catalog.data, providerId);
}
