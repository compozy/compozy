import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_api";
import type { ComputerId } from "@/lib/computer-scope";
import { apiClientFor, apiRequestFailed, requireResponseData } from "@/lib/api-client";
import type { OperationResponse } from "@/lib/api-contract";

import type { SessionPayload } from "../types";
import { throwSessionRequestError } from "./session-api-errors";
import { sessionWorkspacePath } from "./session-workspace-path";

export type SessionMCPSummary = Omit<
  NonNullable<SessionPayload["mcp_summary"]>,
  "hosted_revision"
> & {
  hosted_revision?: number;
};

type SessionMCPRead = OperationResponse<"getSessionMCP", 200>;

// Older clients omit hosted. Prefer the generated contract as soon as it includes the block.
type HostedMCP = SessionMCPRead extends { hosted?: infer Hosted }
  ? NonNullable<Hosted>
  : {
      exposure: "per_source" | "catalog";
      catalog_tools: number;
      servers: {
        name: string;
        source: string;
        owner: string;
        state: "waiting" | "connected" | "not_connected" | "rejected" | "failed";
        reason_code: "" | "not_read" | "runtime_rejected" | "runtime_skipped" | "daemon_failed";
        reason: string;
        listed_tools: number;
        overflow_tools: number;
      }[];
    };

export type SessionMCPHostedServer = HostedMCP["servers"][number];
export type SessionMCPResponse = Omit<SessionMCPRead, "hosted"> & { hosted?: HostedMCP | null };
export type SessionMCPServerRow = SessionMCPResponse["compozy_servers"][number];
export type SessionRuntimeMCPRow = SessionMCPResponse["runtime_servers"]["servers"][number];
export type SessionMCPReloadRecord = NonNullable<SessionMCPResponse["last_reload"]>;

/**
 * Reads what MCP servers one session can use: CompozyOS rows in the session's own profile and
 * project, and the servers its coding agent loads on its own. Cached state only; never probes.
 */
export async function fetchSessionMCP(
  workspaceId: string,
  sessionId: string,
  profile: string | undefined,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<SessionMCPResponse> {
  const { data, error, response } = await apiClientFor(computerId).GET(
    "/api/workspaces/{workspace_id}/sessions/{session_id}/mcp",
    {
      params: {
        path: { workspace_id: sessionWorkspacePath(workspaceId), session_id: sessionId },
        query: profile?.trim() ? { profile: profile.trim() } : undefined,
      },
      signal,
    }
  );
  if (apiRequestFailed(response, error)) {
    throwSessionRequestError(
      response,
      error,
      m.session_api_failed_to_fetch_mcp_servers({}, { locale: getLocale() }),
      sessionId
    );
  }
  return requireResponseData(
    data,
    response,
    m.session_api_failed_to_fetch_mcp_servers({}, { locale: getLocale() })
  );
}

/** The definition a session row names: its owner picks it among same-named ones. */
export interface SessionMCPServerTarget {
  name: string;
  owner: string;
}

/**
 * Asks the daemon to try one of the session's servers again without restarting the runtime, and
 * returns the session's refreshed MCP read.
 */
export async function checkSessionMCPServer(
  workspaceId: string,
  sessionId: string,
  profile: string | undefined,
  target: SessionMCPServerTarget,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<SessionMCPResponse> {
  const owner = target.owner.trim();
  const named = profile?.trim();
  const { data, error, response } = await apiClientFor(computerId).POST(
    "/api/workspaces/{workspace_id}/sessions/{session_id}/mcp/servers/{name}/check",
    {
      params: {
        path: {
          workspace_id: sessionWorkspacePath(workspaceId),
          session_id: sessionId,
          name: target.name,
        },
        query: {
          ...(owner ? { owner } : {}),
          ...(named ? { profile: named } : {}),
        },
      },
      signal,
    }
  );
  if (apiRequestFailed(response, error)) {
    // No session ID: the route checks the session before the server, so a 404 here names the
    // server (removed since the row was read), not the session.
    throwSessionRequestError(
      response,
      error,
      m.session_api_couldnt_check_name({ name: target.name }, { locale: getLocale() })
    );
  }
  return requireResponseData(
    data,
    response,
    m.session_api_couldnt_check_name({ name: target.name }, { locale: getLocale() })
  );
}
