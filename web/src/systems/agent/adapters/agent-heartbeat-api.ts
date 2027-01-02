import type { ToolSummariesResponse } from "@compozy/client";
import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent_editors";
import type { ComputerId } from "@/lib/computer-scope";
import {
  apiClientFor,
  apiClient,
  apiErrorCode,
  apiRequestFailed,
  defaultApiErrorMessage,
  requireResponseData,
} from "@/lib/api-client";

import type {
  AgentHeartbeatHistoryResponse,
  AgentHeartbeatScriptApproval,
  AgentHeartbeatSourceCatalog,
  AgentHeartbeatPayload,
  AgentHeartbeatStatusPayload,
  DeleteAgentHeartbeatParams,
  DeleteAgentHeartbeatResponse,
  PutAgentHeartbeatParams,
  PutAgentHeartbeatResponse,
  RollbackAgentHeartbeatParams,
  RollbackAgentHeartbeatResponse,
  ValidateAgentHeartbeatParams,
  ValidateAgentHeartbeatResponse,
  WakeAgentHeartbeatParams,
  WakeAgentHeartbeatResponse,
} from "../types";
import { AgentApiError, AgentDigestConflictError } from "./agent-api";

function workspaceIdQuery(workspaceId?: string | null): { workspace_id: string } | undefined {
  const trimmed = workspaceId?.trim();
  return trimmed ? { workspace_id: trimmed } : undefined;
}

export async function fetchAgentHeartbeat(
  name: string,
  workspaceId?: string | null,
  signal?: AbortSignal,
  profile?: string,
  computerId?: ComputerId
): Promise<AgentHeartbeatPayload> {
  const { data, error, response } = await apiClientFor(computerId).GET(
    "/api/agents/{name}/heartbeat",
    {
      params: {
        path: { name },
        query: { ...workspaceIdQuery(workspaceId), ...(profile ? { profile } : {}) },
      },
      signal,
    }
  );
  if (apiRequestFailed(response, error)) {
    throw new AgentApiError(
      defaultApiErrorMessage(
        m.agent_editors_failed_to_fetch_heartbeat_for_name({ name }, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }
  return requireResponseData(
    data,
    response,
    m.agent_editors_failed_to_fetch_heartbeat_for_name({ name }, { locale: getLocale() })
  );
}

export async function validateAgentHeartbeat(
  name: string,
  params: ValidateAgentHeartbeatParams,
  signal?: AbortSignal,
  profile?: string
): Promise<ValidateAgentHeartbeatResponse> {
  const { data, error, response } = await apiClient.POST("/api/agents/{name}/heartbeat/validate", {
    params: { path: { name }, query: profile ? { profile } : undefined },
    body: params,
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throw new AgentApiError(
      defaultApiErrorMessage(
        m.agent_editors_failed_to_validate_heartbeat_for_name({ name }, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }
  return requireResponseData(
    data,
    response,
    m.agent_editors_failed_to_validate_heartbeat_for_name({ name }, { locale: getLocale() })
  );
}

export async function putAgentHeartbeat(
  name: string,
  params: PutAgentHeartbeatParams,
  signal?: AbortSignal,
  profile?: string
): Promise<PutAgentHeartbeatResponse> {
  const { data, error, response } = await apiClient.PUT("/api/agents/{name}/heartbeat", {
    params: { path: { name }, query: profile ? { profile } : undefined },
    body: params,
    signal,
  });
  if (apiRequestFailed(response, error)) {
    if (response.status === 409) {
      throw new AgentDigestConflictError(
        defaultApiErrorMessage(
          m.agent_editors_failed_to_update_heartbeat_for_name({ name }, { locale: getLocale() }),
          response,
          error
        )
      );
    }
    throw new AgentApiError(
      defaultApiErrorMessage(
        m.agent_editors_failed_to_update_heartbeat_for_name({ name }, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }
  return requireResponseData(
    data,
    response,
    m.agent_editors_failed_to_update_heartbeat_for_name({ name }, { locale: getLocale() })
  );
}

export async function deleteAgentHeartbeat(
  name: string,
  params: DeleteAgentHeartbeatParams,
  signal?: AbortSignal,
  profile?: string
): Promise<DeleteAgentHeartbeatResponse> {
  const { data, error, response } = await apiClient.DELETE("/api/agents/{name}/heartbeat", {
    params: { path: { name }, query: profile ? { profile } : undefined },
    body: params,
    signal,
  });
  if (apiRequestFailed(response, error)) {
    if (response.status === 409) {
      throw new AgentDigestConflictError(
        defaultApiErrorMessage(
          m.agent_editors_failed_to_delete_heartbeat_for_name({ name }, { locale: getLocale() }),
          response,
          error
        )
      );
    }
    throw new AgentApiError(
      defaultApiErrorMessage(
        m.agent_editors_failed_to_delete_heartbeat_for_name({ name }, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }
  return requireResponseData(
    data,
    response,
    m.agent_editors_failed_to_delete_heartbeat_for_name({ name }, { locale: getLocale() })
  );
}

export async function fetchAgentHeartbeatHistory(
  name: string,
  workspaceId?: string | null,
  signal?: AbortSignal,
  profile?: string
): Promise<AgentHeartbeatHistoryResponse> {
  const { data, error, response } = await apiClient.GET("/api/agents/{name}/heartbeat/history", {
    params: {
      path: { name },
      query: { ...workspaceIdQuery(workspaceId), ...(profile ? { profile } : {}) },
    },
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throw new AgentApiError(
      defaultApiErrorMessage(
        m.agent_editors_failed_to_fetch_heartbeat_history_for_name(
          { name },
          { locale: getLocale() }
        ),
        response,
        error
      ),
      response.status
    );
  }
  return requireResponseData(
    data,
    response,
    m.agent_editors_failed_to_fetch_heartbeat_history_for_name({ name }, { locale: getLocale() })
  );
}

export async function rollbackAgentHeartbeat(
  name: string,
  params: RollbackAgentHeartbeatParams,
  signal?: AbortSignal,
  profile?: string
): Promise<RollbackAgentHeartbeatResponse> {
  const { data, error, response } = await apiClient.POST("/api/agents/{name}/heartbeat/rollback", {
    params: { path: { name }, query: profile ? { profile } : undefined },
    body: params,
    signal,
  });
  if (apiRequestFailed(response, error)) {
    if (response.status === 409) {
      throw new AgentDigestConflictError(
        defaultApiErrorMessage(
          m.agent_editors_failed_to_rollback_heartbeat_for_name({ name }, { locale: getLocale() }),
          response,
          error
        )
      );
    }
    throw new AgentApiError(
      defaultApiErrorMessage(
        m.agent_editors_failed_to_rollback_heartbeat_for_name({ name }, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }
  return requireResponseData(
    data,
    response,
    m.agent_editors_failed_to_rollback_heartbeat_for_name({ name }, { locale: getLocale() })
  );
}

export interface FetchAgentHeartbeatStatusParams {
  profile?: string;
  workspaceId?: string | null;
  sessionId?: string;
  includeSessionHealth?: boolean;
  includeRecentWakeEvents?: boolean;
}

export async function fetchAgentHeartbeatStatus(
  name: string,
  options: FetchAgentHeartbeatStatusParams = {},
  signal?: AbortSignal
): Promise<AgentHeartbeatStatusPayload> {
  const workspace = options.workspaceId?.trim();
  const { data, error, response } = await apiClient.GET("/api/agents/{name}/heartbeat/status", {
    params: {
      path: { name },
      query: {
        ...(options.profile ? { profile: options.profile } : {}),
        ...(workspace ? { workspace_id: workspace } : {}),
        ...(options.sessionId ? { session_id: options.sessionId } : {}),
        ...(options.includeSessionHealth !== undefined
          ? { include_session_health: options.includeSessionHealth }
          : {}),
        ...(options.includeRecentWakeEvents !== undefined
          ? { include_recent_wake_events: options.includeRecentWakeEvents }
          : {}),
      },
    },
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throw new AgentApiError(
      defaultApiErrorMessage(
        m.agent_editors_failed_to_fetch_heartbeat_status_for_name(
          { name },
          { locale: getLocale() }
        ),
        response,
        error
      ),
      response.status
    );
  }
  return requireResponseData(
    data,
    response,
    m.agent_editors_failed_to_fetch_heartbeat_status_for_name({ name }, { locale: getLocale() })
  );
}

export async function wakeAgentHeartbeat(
  name: string,
  params: WakeAgentHeartbeatParams,
  signal?: AbortSignal,
  profile?: string
): Promise<WakeAgentHeartbeatResponse> {
  const { data, error, response } = await apiClient.POST("/api/agents/{name}/heartbeat/wake", {
    params: { path: { name }, query: profile ? { profile } : undefined },
    body: params,
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throw new AgentApiError(
      defaultApiErrorMessage(
        m.agent_editors_failed_to_wake_heartbeat_for_name({ name }, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }
  return requireResponseData(
    data,
    response,
    m.agent_editors_failed_to_wake_heartbeat_for_name({ name }, { locale: getLocale() })
  );
}

/** The source kinds and scripts the agent's check-ins can read, and the daemon's limits. */
export async function fetchAgentHeartbeatSources(
  name: string,
  workspaceId?: string | null,
  signal?: AbortSignal,
  profile?: string,
  computerId?: ComputerId
): Promise<AgentHeartbeatSourceCatalog> {
  const { data, error, response } = await apiClientFor(computerId).GET(
    "/api/agents/{name}/heartbeat/sources",
    {
      params: {
        path: { name },
        query: { ...workspaceIdQuery(workspaceId), ...(profile ? { profile } : {}) },
      },
      signal,
    }
  );
  if (apiRequestFailed(response, error)) {
    throw new AgentApiError(
      defaultApiErrorMessage(
        m.agent_editors_failed_to_fetch_check_in_sources_for_name(
          { name },
          { locale: getLocale() }
        ),
        response,
        error
      ),
      response.status
    );
  }
  return requireResponseData(
    data,
    response,
    m.agent_editors_failed_to_fetch_check_in_sources_for_name({ name }, { locale: getLocale() })
  );
}

/** A refused script approval with the daemon's code, e.g. `source_script_changed`. */
export class AgentHeartbeatScriptApprovalError extends AgentApiError {
  readonly code: string;

  constructor(message: string, status: number, code = "") {
    super(message, status);
    this.name = "AgentHeartbeatScriptApprovalError";
    this.code = code;
  }
}

/**
 * Approves the exact script bytes the operator saw, named by their sha256. The daemon refuses
 * with 409 `source_script_changed` when the file changed since, and 403 for agent callers.
 */
export async function approveAgentHeartbeatScript(
  name: string,
  script: string,
  sha256: string,
  workspaceId?: string | null,
  signal?: AbortSignal,
  profile?: string
): Promise<AgentHeartbeatScriptApproval> {
  const { data, error, response } = await apiClient.POST(
    "/api/agents/{name}/heartbeat/scripts/{script}/approve",
    {
      params: {
        path: { name, script },
        query: { ...workspaceIdQuery(workspaceId), ...(profile ? { profile } : {}) },
      },
      body: { sha256 },
      signal,
    }
  );
  const fallback = m.agent_editors_failed_to_approve_script_script_for_name(
    { script, name },
    { locale: getLocale() }
  );
  if (apiRequestFailed(response, error)) {
    throw new AgentHeartbeatScriptApprovalError(
      defaultApiErrorMessage(fallback, response, error),
      response.status,
      apiErrorCode(error) ?? ""
    );
  }
  return requireResponseData(data, response, fallback);
}

/** Approves the exact check-in authority digest the operator was shown (operator only). */
export async function approveAgentHeartbeatAuthority(
  name: string,
  sha256: string,
  workspaceId?: string | null,
  profile?: string
) {
  const { error, response } = await apiClient.POST(
    "/api/agents/{name}/heartbeat/authority/approve",
    {
      params: {
        path: { name },
        query: { ...workspaceIdQuery(workspaceId), ...(profile ? { profile } : {}) },
      },
      body: { sha256 },
    }
  );
  const fallback = m.agent_editors_failed_to_approve_check_in_changes_for_name(
    { name },
    { locale: getLocale() }
  );
  if (apiRequestFailed(response, error)) {
    throw new AgentApiError(defaultApiErrorMessage(fallback, response, error), response.status);
  }
}

/** One tool the agent can see, reduced to what the check-in write list needs. */
export interface AgentToolChoice {
  check_in_writable: boolean;
  tool_id: string;
  title: string;
  access: string;
  backend: string;
  server?: string;
}

/** The tools the agent sees in this scope, as the daemon's registry resolves them. */
export async function fetchAgentTools(
  name: string,
  workspaceId?: string | null,
  signal?: AbortSignal,
  profile?: string
): Promise<AgentToolChoice[]> {
  const { data, error, response } = await apiClient.GET("/api/tools", {
    params: {
      query: {
        view: "summary",
        agent_name: name,
        ...workspaceIdQuery(workspaceId),
        ...(profile ? { profile } : {}),
      },
    },
    signal,
  });
  const fallback = m.agent_editors_failed_to_list_the_tools_of_name(
    { name },
    { locale: getLocale() }
  );
  if (apiRequestFailed(response, error)) {
    throw new AgentApiError(defaultApiErrorMessage(fallback, response, error), response.status);
  }
  const summary: ToolSummariesResponse = requireResponseData(data, response, fallback);
  return summary.tools.map(({ descriptor }) => ({
    tool_id: descriptor.tool_id,
    title: descriptor.display_title || descriptor.tool_id,
    access: descriptor.access,
    check_in_writable: descriptor.check_in_writable,
    backend: descriptor.backend.kind,
    server: descriptor.backend.mcp_server,
  }));
}
