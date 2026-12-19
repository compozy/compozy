import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/approvals";
import type { ToolApprovalGrant } from "../types";

/**
 * Reads the daemon's `read:<target>@<profile>` access scope: a remembered answer to a
 * cross-project or cross-profile read prompt, never a tool approval.
 */
function accessScopeLabel(accessScope: string, locale: Locale): string {
  const separator = accessScope.lastIndexOf("@");
  const target = separator < 0 ? accessScope : accessScope.slice(0, separator);
  const anyProfile = separator >= 0 && accessScope.slice(separator + 1) === "*";
  const profile = separator < 0 ? "" : accessScope.slice(separator + 1);
  const suffix = anyProfile
    ? m.approvals_any_profile({}, { locale })
    : profile
      ? m.approvals_profile_profile({ profile }, { locale })
      : "";
  if (target === "read:user") return m.approvals_reads_in_user_scope_suffix({ suffix }, { locale });
  if (target === "read:all-projects")
    return m.approvals_reads_across_all_projects_suffix({ suffix }, { locale });
  const workspace = target.replace(/^read:workspace:/, "");
  return m.approvals_reads_in_project_workspace_suffix({ workspace, suffix }, { locale });
}

export function approvalGrantScopeLabel(grant: ToolApprovalGrant, locale: Locale): string {
  if (grant.access_scope) return accessScopeLabel(grant.access_scope, locale);
  if (grant.input_digest) {
    return grant.agent_name
      ? m.approvals_only_this_exact_request({}, { locale })
      : m.approvals_only_this_exact_request_any_agent({}, { locale });
  }
  return grant.agent_name
    ? m.approvals_every_request_from_this_agent({}, { locale })
    : m.approvals_every_request_any_agent({}, { locale });
}

export function approvalGrantDecisionLabel(
  decision: ToolApprovalGrant["decision"],
  locale: Locale
) {
  if (decision === "allow") return m.approvals_allowed({}, { locale });
  if (decision === "reject") return m.approvals_blocked({}, { locale });
  return decision;
}
