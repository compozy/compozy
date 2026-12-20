import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent_editors";
import {
  apiClient,
  apiRequestFailed,
  defaultApiErrorMessage,
  requireResponseData,
} from "@/lib/api-client";

import type {
  AgentSoulHistoryResponse,
  AgentSoulPayload,
  DeleteAgentSoulParams,
  DeleteAgentSoulResponse,
  PutAgentSoulParams,
  PutAgentSoulResponse,
  RollbackAgentSoulParams,
  RollbackAgentSoulResponse,
  ValidateAgentSoulParams,
  ValidateAgentSoulResponse,
} from "../types";
import { AgentApiError, AgentDigestConflictError } from "./agent-api";

function workspaceIdQuery(workspaceId?: string | null): { workspace_id: string } | undefined {
  const trimmed = workspaceId?.trim();
  return trimmed ? { workspace_id: trimmed } : undefined;
}

export async function fetchAgentSoul(
  name: string,
  workspaceId?: string | null,
  signal?: AbortSignal,
  profile?: string
): Promise<AgentSoulPayload> {
  const { data, error, response } = await apiClient.GET("/api/agents/{name}/soul", {
    params: {
      path: { name },
      query: { ...workspaceIdQuery(workspaceId), ...(profile ? { profile } : {}) },
    },
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throw new AgentApiError(
      defaultApiErrorMessage(
        m.agent_editors_failed_to_fetch_soul_for_name({ name }, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }
  return requireResponseData(
    data,
    response,
    m.agent_editors_failed_to_fetch_soul_for_name({ name }, { locale: getLocale() })
  );
}

export async function validateAgentSoul(
  name: string,
  params: ValidateAgentSoulParams,
  signal?: AbortSignal,
  profile?: string
): Promise<ValidateAgentSoulResponse> {
  const { data, error, response } = await apiClient.POST("/api/agents/{name}/soul/validate", {
    params: { path: { name }, query: profile ? { profile } : undefined },
    body: params,
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throw new AgentApiError(
      defaultApiErrorMessage(
        m.agent_editors_failed_to_validate_soul_for_name({ name }, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }
  return requireResponseData(
    data,
    response,
    m.agent_editors_failed_to_validate_soul_for_name({ name }, { locale: getLocale() })
  );
}

export async function putAgentSoul(
  name: string,
  params: PutAgentSoulParams,
  signal?: AbortSignal,
  profile?: string
): Promise<PutAgentSoulResponse> {
  const { data, error, response } = await apiClient.PUT("/api/agents/{name}/soul", {
    params: { path: { name }, query: profile ? { profile } : undefined },
    body: params,
    signal,
  });
  if (apiRequestFailed(response, error)) {
    if (response.status === 409) {
      throw new AgentDigestConflictError(
        defaultApiErrorMessage(
          m.agent_editors_failed_to_update_soul_for_name({ name }, { locale: getLocale() }),
          response,
          error
        )
      );
    }
    throw new AgentApiError(
      defaultApiErrorMessage(
        m.agent_editors_failed_to_update_soul_for_name({ name }, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }
  return requireResponseData(
    data,
    response,
    m.agent_editors_failed_to_update_soul_for_name({ name }, { locale: getLocale() })
  );
}

export async function deleteAgentSoul(
  name: string,
  params: DeleteAgentSoulParams,
  signal?: AbortSignal,
  profile?: string
): Promise<DeleteAgentSoulResponse> {
  const { data, error, response } = await apiClient.DELETE("/api/agents/{name}/soul", {
    params: { path: { name }, query: profile ? { profile } : undefined },
    body: params,
    signal,
  });
  if (apiRequestFailed(response, error)) {
    if (response.status === 409) {
      throw new AgentDigestConflictError(
        defaultApiErrorMessage(
          m.agent_editors_failed_to_delete_soul_for_name({ name }, { locale: getLocale() }),
          response,
          error
        )
      );
    }
    throw new AgentApiError(
      defaultApiErrorMessage(
        m.agent_editors_failed_to_delete_soul_for_name({ name }, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }
  return requireResponseData(
    data,
    response,
    m.agent_editors_failed_to_delete_soul_for_name({ name }, { locale: getLocale() })
  );
}

export async function fetchAgentSoulHistory(
  name: string,
  workspaceId?: string | null,
  signal?: AbortSignal,
  profile?: string
): Promise<AgentSoulHistoryResponse> {
  const { data, error, response } = await apiClient.GET("/api/agents/{name}/soul/history", {
    params: {
      path: { name },
      query: { ...workspaceIdQuery(workspaceId), ...(profile ? { profile } : {}) },
    },
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throw new AgentApiError(
      defaultApiErrorMessage(
        m.agent_editors_failed_to_fetch_soul_history_for_name({ name }, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }
  return requireResponseData(
    data,
    response,
    m.agent_editors_failed_to_fetch_soul_history_for_name({ name }, { locale: getLocale() })
  );
}

export async function rollbackAgentSoul(
  name: string,
  params: RollbackAgentSoulParams,
  signal?: AbortSignal,
  profile?: string
): Promise<RollbackAgentSoulResponse> {
  const { data, error, response } = await apiClient.POST("/api/agents/{name}/soul/rollback", {
    params: { path: { name }, query: profile ? { profile } : undefined },
    body: params,
    signal,
  });
  if (apiRequestFailed(response, error)) {
    if (response.status === 409) {
      throw new AgentDigestConflictError(
        defaultApiErrorMessage(
          m.agent_editors_failed_to_rollback_soul_for_name({ name }, { locale: getLocale() }),
          response,
          error
        )
      );
    }
    throw new AgentApiError(
      defaultApiErrorMessage(
        m.agent_editors_failed_to_rollback_soul_for_name({ name }, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }
  return requireResponseData(
    data,
    response,
    m.agent_editors_failed_to_rollback_soul_for_name({ name }, { locale: getLocale() })
  );
}
