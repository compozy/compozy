import type { MCPAuthNoticePayload, MCPAuthNoticeTarget, SettingsMCPServerEntry } from "../types";
import { deriveMCPAuthFilter } from "./mcp-status-view-model";

const MCP_SETTINGS_PATH = "/settings/mcp";
/** A `workspace_profile` scope ID reads `<workspace_id>@pf:<profile_name>`. */
const WORKSPACE_PROFILE_SEPARATOR = "@pf:";

/**
 * Settings › MCP servers opened on one sign-in target: the server's name, owner and credential
 * scope. Same-named servers can exist in several scopes, so the name alone selects nothing.
 * The notice ID makes each new notice a new route, so it opens on its row again.
 */
export function mcpAuthNoticeLocation(
  target: MCPAuthNoticeTarget,
  noticeId: string
): {
  pathname: string;
  search: Record<string, string>;
} {
  return {
    pathname: MCP_SETTINGS_PATH,
    search: {
      server: target.server_name,
      owner: target.owner,
      scope: target.scope,
      ...(target.scope_id ? { scope_id: target.scope_id } : {}),
      notice: noticeId,
    },
  };
}

/** The notice a Settings › MCP servers route opened from, or undefined when it names none. */
export function mcpAuthNoticeIdFromSearch(search: Record<string, unknown>): string | undefined {
  return searchText(search.notice);
}

/** The sign-in target a Settings › MCP servers route names, or undefined when it names none. */
export function mcpAuthNoticeTargetFromSearch(
  search: Record<string, unknown>
): MCPAuthNoticeTarget | undefined {
  const server = searchText(search.server);
  const owner = searchText(search.owner);
  const scope = searchText(search.scope);
  if (server === undefined || owner === undefined || scope === undefined) return undefined;
  const scopeId = searchText(search.scope_id);
  return {
    server_name: server,
    owner,
    scope,
    ...(scopeId === undefined ? {} : { scope_id: scopeId }),
  };
}

function searchText(value: unknown): string | undefined {
  // The router reads a numeric search value as a number.
  if (typeof value === "number") return String(value);
  if (typeof value !== "string") return undefined;
  const text = value.trim();
  return text === "" ? undefined : text;
}

/** The project whose lane lists the target's row, or null for the personal lane. */
export function mcpAuthNoticeWorkspaceId(target: MCPAuthNoticeTarget): string | null {
  const scopeId = target.scope_id?.trim() ?? "";
  if (target.scope === "workspace") return scopeId === "" ? null : scopeId;
  if (target.scope !== "workspace_profile") return null;
  const end = scopeId.indexOf(WORKSPACE_PROFILE_SEPARATOR);
  return end > 0 ? scopeId.slice(0, end) : null;
}

/** Whether a Settings row is the exact definition whose sign-in the notice names. */
export function mcpAuthNoticeMatches(
  server: SettingsMCPServerEntry,
  target: MCPAuthNoticeTarget
): boolean {
  if (server.name !== target.server_name) return false;
  if ((server.owner?.trim() || "manual") !== target.owner) return false;
  const filter = deriveMCPAuthFilter(server);
  if (filter === null) return false;
  const scopeId = target.scope_id ?? "";
  switch (target.scope) {
    case "user":
      return filter.scope === "user";
    case "profile":
      return filter.scope === "profile" && filter.profile === scopeId && !filter.workspace_id;
    case "workspace":
      return filter.scope === "workspace" && filter.workspace_id === scopeId;
    case "workspace_profile":
      return (
        filter.scope === "profile" &&
        Boolean(filter.workspace_id) &&
        `${filter.workspace_id}${WORKSPACE_PROFILE_SEPARATOR}${filter.profile}` === scopeId
      );
    default:
      return false;
  }
}

/** "HTTP 400 invalid_grant": the status and OAuth code, never the provider's description. */
export function mcpAuthNoticeFailure(notice: MCPAuthNoticePayload): string {
  const code = notice.oauth_error.trim();
  return notice.http_status ? `HTTP ${notice.http_status} ${code}`.trim() : code;
}
