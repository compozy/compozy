import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/settings_mcp";
import type {
  SettingsMCPEnablementFilter,
  SettingsMCPServerEntry,
  SettingsMCPServerTarget,
} from "../types";

type MCPManagementTarget = Exclude<SettingsMCPServerTarget, "auto">;

export type MCPManagementFilter = { owner?: string } & (
  | { scope: "user"; target?: MCPManagementTarget }
  | { scope: "profile"; target?: MCPManagementTarget; profile: string; workspace_id?: string }
  | {
      scope: "workspace";
      target?: MCPManagementTarget;
      workspace_id: string;
    }
);

/** Resolves the exact config owner that the daemon selected for an MCP row. */
export function deriveMCPManagementFilter(
  server: SettingsMCPServerEntry
): MCPManagementFilter | null {
  const source = server.source_metadata?.effective_source;
  if (source?.kind === "extension") {
    const owner = server.owner?.trim();
    if (!owner?.startsWith("extension:")) return null;
    if (source.scope === "user") return { scope: "user", owner };
    if (source.scope === "workspace" && source.workspace_id?.trim()) {
      return { scope: "workspace", workspace_id: source.workspace_id.trim(), owner };
    }
    if (source.scope === "profile" && source.profile?.trim()) {
      const workspaceId = source.workspace_id?.trim();
      return {
        scope: "profile",
        profile: source.profile.trim(),
        owner,
        ...(workspaceId ? { workspace_id: workspaceId } : {}),
      };
    }
    return null;
  }
  switch (source?.kind) {
    case "global-config":
      return source.scope === "user" ? { scope: "user", target: "config" } : null;
    case "global-mcp-sidecar":
      return source.scope === "user" ? { scope: "user", target: "sidecar" } : null;
    case "profile-config":
    case "profile-mcp-sidecar": {
      if (source.scope !== "profile") return null;
      const profile = source.profile?.trim();
      if (!profile) return null;
      const workspaceId = source.workspace_id?.trim();
      return {
        scope: "profile",
        target: source.kind === "profile-config" ? "config" : "sidecar",
        profile,
        ...(workspaceId ? { workspace_id: workspaceId } : {}),
      };
    }
    case "workspace-config":
    case "workspace-mcp-sidecar": {
      if (source.scope !== "workspace") return null;
      const workspaceId = source.workspace_id?.trim();
      if (!workspaceId) return null;
      return {
        scope: "workspace",
        target: source.kind === "workspace-config" ? "config" : "sidecar",
        workspace_id: workspaceId,
      };
    }
    default:
      return null;
  }
}

export function mcpManagementScopeLabel(
  server: SettingsMCPServerEntry,
  locale: Locale = getLocale()
): string | null {
  const filter = deriveMCPManagementFilter(server);
  if (!filter) return null;
  if (filter.scope === "workspace")
    return m.settings_mcp_project_workspace_id({ workspace_id: filter.workspace_id }, { locale });
  if (filter.scope === "profile")
    return m.settings_mcp_profile_profile({ profile: filter.profile }, { locale });
  return "personal";
}

export function deriveMCPEnablementFilter(
  server: SettingsMCPServerEntry
): SettingsMCPEnablementFilter | null {
  const source = server.source_metadata?.effective_source;
  const definitionSource = server.definition_source;
  const declaringFile = definitionSource ? { definition_source: definitionSource } : {};
  if (
    source?.kind === "workspace-profile-config" ||
    source?.kind === "workspace-profile-mcp-sidecar" ||
    source?.kind === "workspace-agent-file" ||
    source?.kind === "global-agent-file"
  ) {
    if (source.scope === "user") return { scope: "user", ...declaringFile };
    const profile = source.profile?.trim();
    const workspaceId = source.workspace_id?.trim();
    if (source.scope === "workspace" && workspaceId) {
      return { scope: "workspace", workspace_id: workspaceId, ...declaringFile };
    }
    if (source.scope === "profile" && profile) {
      return { scope: "profile", profile, workspace_id: workspaceId, ...declaringFile };
    }
    return null;
  }
  const filter = deriveMCPManagementFilter(server);
  return filter ? { ...filter, ...declaringFile } : null;
}

/** Full definition identity for selection and React keys; names may repeat across owners and scopes. */
export function mcpDefinitionKey(server: SettingsMCPServerEntry): string {
  const filter = deriveMCPManagementFilter(server);
  return JSON.stringify([
    server.owner ?? "manual",
    server.name,
    server.definition_source ?? "",
    filter?.scope ?? server.scope,
    filter && "profile" in filter ? filter.profile : (server.profile ?? ""),
    filter && "workspace_id" in filter ? (filter.workspace_id ?? "") : (server.workspace_id ?? ""),
  ]);
}
