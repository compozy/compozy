import type { ToolApprovalGrant } from "../types";

/**
 * Reads the daemon's `read:<target>@<profile>` access scope: a remembered answer to a
 * cross-project or cross-profile read prompt, never a tool approval.
 */
function accessScopeLabel(accessScope: string): string {
  const separator = accessScope.lastIndexOf("@");
  const target = separator < 0 ? accessScope : accessScope.slice(0, separator);
  const anyProfile = separator >= 0 && accessScope.slice(separator + 1) === "*";
  const profile = separator < 0 ? "" : accessScope.slice(separator + 1);
  const suffix = anyProfile ? ", any profile" : profile ? `, profile ${profile}` : "";
  if (target === "read:user") return `Reads in User scope${suffix}`;
  if (target === "read:all-projects") return `Reads across All projects${suffix}`;
  const workspace = target.replace(/^read:workspace:/, "");
  return `Reads in project ${workspace}${suffix}`;
}

export function approvalGrantScopeLabel(grant: ToolApprovalGrant): string {
  if (grant.access_scope) return accessScopeLabel(grant.access_scope);
  if (grant.input_digest) {
    return grant.agent_name ? "Only this exact request" : "Only this exact request, any agent";
  }
  return grant.agent_name ? "Every request from this agent" : "Every request, any agent";
}

export function approvalGrantDecisionLabel(decision: ToolApprovalGrant["decision"]) {
  if (decision === "allow") return "Allowed";
  if (decision === "reject") return "Blocked";
  return decision;
}
