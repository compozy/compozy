import type { ProviderReviewer } from "@/systems/providers";
import { useRolesStatus } from "@/systems/settings";
import { GLOBAL_SCOPE } from "../lib/agent-instance";
import { AGENT_PLACE_LATER } from "../lib/agent-create-draft";

// The daemon can inherit the agent model even when the ACP provider has no reviewer.
export function useActionReviewer(workspace: string | null, enabled: boolean): ProviderReviewer {
  const project =
    workspace && workspace !== GLOBAL_SCOPE && workspace !== AGENT_PLACE_LATER
      ? workspace
      : undefined;
  const status = useRolesStatus(project, enabled);
  const review = status.data?.roles.find(role => role.role === "action_review");
  if (!review) return "unknown";
  // Role status cannot confirm that the daemon can prepare a route for the next session.
  return review.enabled && !review.diagnostics?.length ? "unknown" : "unavailable";
}
