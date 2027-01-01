import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent_editors";
import {
  apiClient,
  apiErrorCode,
  apiRequestFailed,
  defaultApiErrorMessage,
  requireResponseData,
} from "@/lib/api-client";

import type { AgentMemoryChange, AgentMemoryDocument } from "../types";
import { AgentApiError } from "./agent-api";

/** A refused read or undo of one change. `code` is the reason that the daemon gives. */
export class AgentMemoryChangeError extends AgentApiError {
  readonly code: string | undefined;

  constructor(message: string, status: number, code?: string) {
    super(message, status);
    this.name = "AgentMemoryChangeError";
    this.code = code;
  }
}

/** Where a memory lives: one profile, and the project that the window reads. */
export interface AgentMemoryScope {
  workspace: string | null;
  profile: string;
}

function changeParams(name: string, { workspace, profile }: AgentMemoryScope) {
  return { path: { name }, query: { profile, ...(workspace ? { workspace } : {}) } };
}

function changeFailure(fallback: string, response: Response, error: unknown) {
  return new AgentMemoryChangeError(
    defaultApiErrorMessage(fallback, response, error),
    response.status,
    apiErrorCode(error)
  );
}

/** Each recorded change, newest first. The daemon keeps the last 200. */
export async function fetchAgentMemoryChanges(
  name: string,
  scope: AgentMemoryScope,
  signal?: AbortSignal
): Promise<AgentMemoryChange[]> {
  const fallback = m.agent_editors_memory_changes_failed({}, { locale: getLocale() });
  const { data, error, response } = await apiClient.GET("/api/agents/{name}/memory/changes", {
    params: changeParams(name, scope),
    signal,
  });
  if (apiRequestFailed(response, error)) throw changeFailure(fallback, response, error);
  return requireResponseData(data, response, fallback).changes;
}

/** Reverses one change and keeps the later ones. */
export async function undoAgentMemoryChange(
  name: string,
  scope: AgentMemoryScope,
  id: string
): Promise<AgentMemoryDocument> {
  const fallback = m.agent_editors_memory_undo_failed({}, { locale: getLocale() });
  const { path, query } = changeParams(name, scope);
  const { data, error, response } = await apiClient.POST(
    "/api/agents/{name}/memory/changes/{id}/undo",
    { params: { path: { ...path, id }, query } }
  );
  if (apiRequestFailed(response, error)) throw changeFailure(fallback, response, error);
  return requireResponseData(data, response, fallback);
}
