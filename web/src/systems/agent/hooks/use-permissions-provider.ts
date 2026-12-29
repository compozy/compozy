import * as m from "@compozy/i18n/messages/agent_editors";
import { useLocale } from "@compozy/i18n/react";
import { providerReviewer, useProviders, type ProviderReviewer } from "@/systems/providers";

import { useRolesStatus } from "@/systems/settings";
import { GLOBAL_SCOPE } from "../lib/agent-instance";
import { AGENT_PLACE_LATER } from "../lib/agent-create-draft";
import type { AgentPayload } from "../types";

// The daemon can inherit the agent model even when the ACP provider has no reviewer.
export function useActionReviewer(workspace: string | null, enabled: boolean): ProviderReviewer {
  const project =
    workspace && workspace !== GLOBAL_SCOPE && workspace !== AGENT_PLACE_LATER
      ? workspace
      : undefined;
  const status = useRolesStatus(project, enabled);
  const review = status.data?.roles.find(role => role.role === "action_review");
  if (!review) return "unknown";
  return review.enabled && !review.diagnostics?.length ? "available" : "unavailable";
}

/** The display name of the provider the agent resolves to and whether it declares a reviewer. */
export function usePermissionsProvider(agent: AgentPayload, workspace: string | null) {
  const locale = useLocale();

  const alwaysOn = agent.kind === "always_on";
  const reviewer = useActionReviewer(workspace, alwaysOn);
  const providers = useProviders();
  const providerId = agent.provider || agent.effective_runtime?.provider || "";
  const summary = providers.data?.providers.find(provider => provider.name === providerId);
  return {
    providerName:
      summary?.display_name || providerId || m.agent_editors_this_provider({}, { locale }),
    reviewer: alwaysOn ? reviewer : providerReviewer(summary),
  };
}
