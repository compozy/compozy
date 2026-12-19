import * as m from "@compozy/i18n/messages/agent_editors";
import { useLocale } from "@compozy/i18n/react";
import { providerReviewer, useProviders } from "@/systems/providers";

import type { AgentPayload } from "../types";

/** The display name of the provider the agent resolves to and whether it declares a reviewer. */
export function usePermissionsProvider(agent: AgentPayload) {
  const locale = useLocale();

  const providers = useProviders();
  const providerId = agent.provider || agent.effective_runtime?.provider || "";
  const summary = providers.data?.providers.find(provider => provider.name === providerId);
  return {
    providerName:
      summary?.display_name || providerId || m.agent_editors_this_provider({}, { locale }),
    reviewer: providerReviewer(summary),
  };
}
