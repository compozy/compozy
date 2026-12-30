import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent_editors";
import {
  apiClient,
  apiRequestFailed,
  defaultApiErrorMessage,
  requireResponseData,
} from "@/lib/api-client";

import type {
  AddAgentMemoryParams,
  AgentMemoryDocument,
  AgentMemoryHistoryResponse,
  PutAgentMemoryParams,
  RemoveAgentMemoryParams,
  RemoveAgentMemoryResponse,
  ReplaceAgentMemoryParams,
  RollbackAgentMemoryParams,
  SearchAgentMemoryParams,
  SearchAgentMemoryResponse,
  ValidateAgentMemoryParams,
  ValidateAgentMemoryResponse,
} from "../types";
import { AgentApiError, AgentDigestConflictError } from "./agent-api";

function memoryParams(name: string, workspace?: string | null, profile?: string) {
  const selector = workspace?.trim();
  return {
    path: { name },
    query: { ...(selector ? { workspace: selector } : {}), ...(profile ? { profile } : {}) },
  };
}

function memoryFailure(fallback: string, response: Response, error: unknown) {
  const message = defaultApiErrorMessage(fallback, response, error);
  // `agent_memory_conflict`: the file moved on, and the caller rereads it.
  return response.status === 409
    ? new AgentDigestConflictError(message)
    : new AgentApiError(message, response.status);
}

export async function fetchAgentMemory(
  name: string,
  workspace?: string | null,
  signal?: AbortSignal,
  profile?: string
): Promise<AgentMemoryDocument> {
  const fallback = m.agent_editors_failed_to_fetch_memory_for_name(
    { name },
    { locale: getLocale() }
  );
  const { data, error, response } = await apiClient.GET("/api/agents/{name}/memory", {
    params: memoryParams(name, workspace, profile),
    signal,
  });
  if (apiRequestFailed(response, error)) throw memoryFailure(fallback, response, error);
  return requireResponseData(data, response, fallback);
}

export async function putAgentMemory(
  name: string,
  params: PutAgentMemoryParams,
  workspace?: string | null,
  signal?: AbortSignal,
  profile?: string
): Promise<AgentMemoryDocument> {
  const fallback = m.agent_editors_failed_to_update_memory_for_name(
    { name },
    { locale: getLocale() }
  );
  const { data, error, response } = await apiClient.PUT("/api/agents/{name}/memory", {
    params: memoryParams(name, workspace, profile),
    body: params,
    signal,
  });
  if (apiRequestFailed(response, error)) throw memoryFailure(fallback, response, error);
  return requireResponseData(data, response, fallback);
}

export async function addAgentMemory(
  name: string,
  params: AddAgentMemoryParams,
  workspace?: string | null,
  signal?: AbortSignal,
  profile?: string
): Promise<AgentMemoryDocument> {
  const fallback = m.agent_editors_failed_to_add_a_note_for_name({ name }, { locale: getLocale() });
  const { data, error, response } = await apiClient.POST("/api/agents/{name}/memory/entries", {
    params: memoryParams(name, workspace, profile),
    body: params,
    signal,
  });
  if (apiRequestFailed(response, error)) throw memoryFailure(fallback, response, error);
  return requireResponseData(data, response, fallback);
}

export async function replaceAgentMemory(
  name: string,
  params: ReplaceAgentMemoryParams,
  workspace?: string | null,
  signal?: AbortSignal,
  profile?: string
): Promise<AgentMemoryDocument> {
  const fallback = m.agent_editors_failed_to_change_a_note_for_name(
    { name },
    { locale: getLocale() }
  );
  const { data, error, response } = await apiClient.PATCH("/api/agents/{name}/memory/entries", {
    params: memoryParams(name, workspace, profile),
    body: params,
    signal,
  });
  if (apiRequestFailed(response, error)) throw memoryFailure(fallback, response, error);
  return requireResponseData(data, response, fallback);
}

export async function removeAgentMemory(
  name: string,
  params: RemoveAgentMemoryParams,
  workspace?: string | null,
  signal?: AbortSignal,
  profile?: string
): Promise<RemoveAgentMemoryResponse> {
  const fallback = m.agent_editors_failed_to_remove_a_note_for_name(
    { name },
    { locale: getLocale() }
  );
  const { data, error, response } = await apiClient.DELETE("/api/agents/{name}/memory/entries", {
    params: memoryParams(name, workspace, profile),
    body: params,
    signal,
  });
  if (apiRequestFailed(response, error)) throw memoryFailure(fallback, response, error);
  return requireResponseData(data, response, fallback);
}

export async function searchAgentMemory(
  name: string,
  params: SearchAgentMemoryParams,
  workspace?: string | null,
  signal?: AbortSignal,
  profile?: string
): Promise<SearchAgentMemoryResponse> {
  const fallback = m.agent_editors_failed_to_search_memory_for_name(
    { name },
    { locale: getLocale() }
  );
  const { data, error, response } = await apiClient.POST("/api/agents/{name}/memory/search", {
    params: memoryParams(name, workspace, profile),
    body: params,
    signal,
  });
  if (apiRequestFailed(response, error)) throw memoryFailure(fallback, response, error);
  return requireResponseData(data, response, fallback);
}

export async function validateAgentMemory(
  name: string,
  params: ValidateAgentMemoryParams,
  workspace?: string | null,
  signal?: AbortSignal,
  profile?: string
): Promise<ValidateAgentMemoryResponse> {
  const fallback = m.agent_editors_failed_to_validate_memory_for_name(
    { name },
    { locale: getLocale() }
  );
  const { data, error, response } = await apiClient.POST("/api/agents/{name}/memory/validate", {
    params: memoryParams(name, workspace, profile),
    body: params,
    signal,
  });
  if (apiRequestFailed(response, error)) throw memoryFailure(fallback, response, error);
  return requireResponseData(data, response, fallback);
}

export async function fetchAgentMemoryHistory(
  name: string,
  workspace?: string | null,
  signal?: AbortSignal,
  profile?: string
): Promise<AgentMemoryHistoryResponse> {
  const fallback = m.agent_editors_failed_to_fetch_memory_history_for_name(
    { name },
    { locale: getLocale() }
  );
  const { data, error, response } = await apiClient.GET("/api/agents/{name}/memory/history", {
    params: memoryParams(name, workspace, profile),
    signal,
  });
  if (apiRequestFailed(response, error)) throw memoryFailure(fallback, response, error);
  return requireResponseData(data, response, fallback);
}

export async function rollbackAgentMemory(
  name: string,
  params: RollbackAgentMemoryParams,
  workspace?: string | null,
  signal?: AbortSignal,
  profile?: string
): Promise<AgentMemoryDocument> {
  const fallback = m.agent_editors_failed_to_go_back_to_that_version_for(
    { name },
    { locale: getLocale() }
  );
  const { data, error, response } = await apiClient.POST("/api/agents/{name}/memory/rollback", {
    params: memoryParams(name, workspace, profile),
    body: params,
    signal,
  });
  if (apiRequestFailed(response, error)) throw memoryFailure(fallback, response, error);
  return requireResponseData(data, response, fallback);
}

export async function fetchAgentArchive(
  name: string,
  workspace: string | null,
  profile: string,
  signal?: AbortSignal
): Promise<AgentMemoryDocument> {
  const fallback = m.agent_editors_failed_to_fetch_memory_for_name(
    { name },
    { locale: getLocale() }
  );
  const { data, error, response } = await apiClient.GET("/api/agents/{name}/memory/archive", {
    params: memoryParams(name, workspace, profile),
    signal,
  });
  if (apiRequestFailed(response, error)) throw memoryFailure(fallback, response, error);
  return requireResponseData(data, response, fallback);
}

export async function changeMemoryEntry(
  name: string,
  workspace: string | null,
  profile: string,
  digest: string,
  text: string | null
) {
  const { path, query } = memoryParams(name, workspace, profile);
  const params = { path: { ...path, entry_digest: digest }, query };
  const route = "/api/agents/{name}/memory/entries/{entry_digest}";
  const fallback = m.agent_editors_failed_to_update_memory_for_name(
    { name },
    { locale: getLocale() }
  );
  const { data, error, response } =
    text === null
      ? await apiClient.DELETE(route, { params })
      : await apiClient.PATCH(route, { params, body: { text } });
  if (apiRequestFailed(response, error)) throw memoryFailure(fallback, response, error);
  return requireResponseData(data, response, fallback);
}

export async function setAutomaticMemory(id: string, profile: string, enabled: boolean) {
  const { data, error, response } = await apiClient.PATCH("/api/agent-instances/{id}", {
    params: { path: { id }, query: { profile } },
    body: { auto_memory_enabled: enabled },
  });
  const fallback = m.agent_editors_memory_setting_error({}, { locale: getLocale() });
  if (apiRequestFailed(response, error)) throw memoryFailure(fallback, response, error);
  return requireResponseData(data, response, fallback).instance;
}
