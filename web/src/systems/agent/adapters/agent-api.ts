import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent";
import {
  apiClient,
  apiClientFor,
  apiErrorCode,
  apiErrorMessage,
  apiRequestFailed,
  defaultApiErrorMessage,
  requireResponseData,
  type ComputerId,
} from "@/lib/api-client";

import type {
  AgentAggregateFilter,
  AgentCatalogFilter,
  AgentCatalogResponse,
  AgentPayload,
  AgentResponse,
  CreateAgentParams,
  DeleteAgentResponse,
  DuplicateAgentParams,
  SessionAgentChoices,
  UpdateAgentParams,
} from "../types";

/** The daemon's code for a request that the permissions of this device do not include. */
export const REMOTE_SCOPE_DENIED_CODE = "remote_scope_denied";

export async function fetchAgentCatalog(
  params: AgentCatalogFilter,
  signal?: AbortSignal
): Promise<AgentCatalogResponse> {
  const { data, error, response } = await apiClient.GET("/api/agents/catalog", {
    params: { query: params },
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throw new AgentApiError(
      defaultApiErrorMessage(
        m.agent_failed_to_fetch_agent_catalog({}, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }
  return requireResponseData(
    data,
    response,
    m.agent_failed_to_fetch_agent_catalog({}, { locale: getLocale() })
  );
}

/**
 * User agents plus every project's agents for one concrete profile (operator
 * only), one row per `(workspace_id, name)`, paged by that pair.
 */
export async function fetchAgentAggregate(
  params: Omit<AgentAggregateFilter, "all_workspaces">,
  signal?: AbortSignal
): Promise<AgentCatalogResponse> {
  const { data, error, response } = await apiClient.GET("/api/agents/aggregate", {
    params: { query: { ...params, all_workspaces: true } },
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throw new AgentApiError(
      defaultApiErrorMessage(
        m.agent_failed_to_fetch_agent_catalog({}, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }
  return requireResponseData(
    data,
    response,
    m.agent_failed_to_fetch_agent_catalog({}, { locale: getLocale() })
  );
}

export type AgentApiErrorKind = "digest_conflict" | "target_exists" | "generic";

export function isAgentNotFound(error: unknown) {
  return error instanceof AgentApiError && error.status === 404;
}

export class AgentApiError extends Error {
  status: number;
  readonly kind: AgentApiErrorKind;

  constructor(message: string, status: number, kind: AgentApiErrorKind = "generic") {
    super(message);
    this.name = "AgentApiError";
    this.status = status;
    this.kind = kind;
  }
}

export class AgentDigestConflictError extends AgentApiError {
  override readonly kind = "digest_conflict" as const;

  constructor(message: string) {
    super(message, 409, "digest_conflict");
    this.name = "AgentDigestConflictError";
  }
}

export class AgentTargetExistsError extends AgentApiError {
  override readonly kind = "target_exists" as const;

  constructor(message: string) {
    super(message, 409, "target_exists");
    this.name = "AgentTargetExistsError";
  }
}

export function isAgentDigestConflict(error: unknown): error is AgentDigestConflictError {
  return (
    error instanceof AgentDigestConflictError ||
    (error instanceof AgentApiError && error.kind === "digest_conflict" && error.status === 409)
  );
}

export function isAgentTargetExists(error: unknown): error is AgentTargetExistsError {
  return (
    error instanceof AgentTargetExistsError ||
    (error instanceof AgentApiError && error.kind === "target_exists" && error.status === 409)
  );
}

/** Compose fallback context with backend detail and status — never drop the agent name. */
function composeAgentApiErrorMessage(fallback: string, response: Response, error: unknown): string {
  const detail = apiErrorMessage(error);
  if (detail) {
    return `${fallback}: ${detail} (${response.status})`;
  }
  return `${fallback}: ${response.status}`;
}

/**
 * The agents of one profile. A device without the settings permission may not read the definitions,
 * so it gets the choices that a session needs. An older computer has no such read, so its refusal
 * stands.
 */
export async function fetchAgents(
  workspace?: string | null,
  signal?: AbortSignal,
  profile?: string,
  computerId?: ComputerId
): Promise<AgentPayload[]> {
  const { data, error, response } = await apiClientFor(computerId).GET("/api/agents", {
    params: { query: { ...agentWorkspaceQuery(workspace), ...(profile ? { profile } : {}) } },
    signal,
  });
  if (apiRequestFailed(response, error)) {
    const refusal = agentListError(response, error);
    if (apiErrorCode(error) !== REMOTE_SCOPE_DENIED_CODE) throw refusal;
    try {
      const choices = await fetchSessionAgentChoices(workspace, signal, profile, computerId);
      return choices.agents.map(agentFromChoice);
    } catch (choicesError) {
      throw isAgentNotFound(choicesError) ? refusal : choicesError;
    }
  }
  return requireResponseData(
    data,
    response,
    m.agent_failed_to_fetch_agents({}, { locale: getLocale() })
  ).agents;
}

/** The read of the agent switch: it needs only the permission to operate sessions. */
export async function fetchSessionAgentChoices(
  workspace?: string | null,
  signal?: AbortSignal,
  profile?: string,
  computerId?: ComputerId
): Promise<SessionAgentChoices> {
  const { data, error, response } = await apiClientFor(computerId).GET(
    "/api/sessions/agent-choices",
    {
      params: { query: { ...agentWorkspaceQuery(workspace), ...(profile ? { profile } : {}) } },
      signal,
    }
  );
  if (apiRequestFailed(response, error)) throw agentListError(response, error);
  return requireResponseData(
    data,
    response,
    m.agent_failed_to_fetch_agents({}, { locale: getLocale() })
  );
}

function agentListError(response: Response, error: unknown) {
  return new AgentApiError(
    defaultApiErrorMessage(
      m.agent_failed_to_fetch_agents({}, { locale: getLocale() }),
      response,
      error
    ),
    response.status
  );
}

/**
 * A choice in the shape that the session screens read. The empty fields are the parts that the
 * daemon keeps from this device: they are unknown here, not absent from the definition.
 */
function agentFromChoice({
  appearance,
  ...choice
}: SessionAgentChoices["agents"][number]): AgentPayload {
  const { provider, model, reasoning_effort, speed, fallback_chain } = choice;
  return {
    ...choice,
    resolved_appearance: appearance,
    effective_runtime: {
      provider,
      model,
      reasoning_effort,
      speed,
      fallback_chain,
      sources: { provider: "" },
    },
    prompt: "",
    origin: "global",
    definition_digest: "",
  };
}

export async function fetchAgent(
  name: string,
  workspace?: string | null,
  signal?: AbortSignal,
  profile?: string
): Promise<AgentPayload> {
  const { data, error, response } = await apiClient.GET("/api/agents/{name}", {
    params: {
      path: { name },
      query: { ...agentWorkspaceQuery(workspace), ...(profile ? { profile } : {}) },
    },
    signal,
  });
  if (apiRequestFailed(response, error)) {
    if (response.status === 404) {
      throw new AgentApiError(m.agent_agent_not_found_name({ name }, { locale: getLocale() }), 404);
    }
    throw new AgentApiError(
      defaultApiErrorMessage(
        m.agent_failed_to_fetch_agent_name({ name }, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }
  return requireResponseData(
    data,
    response,
    m.agent_failed_to_fetch_agent_name({ name }, { locale: getLocale() })
  ).agent;
}

export async function createAgent(
  params: CreateAgentParams,
  signal?: AbortSignal,
  profile?: string
): Promise<AgentResponse> {
  const { data, error, response } = await apiClient.POST("/api/agents", {
    params: { query: profile ? { profile } : undefined },
    body: params,
    signal,
  });

  if (apiRequestFailed(response, error)) {
    if (response.status === 409) {
      throw new AgentTargetExistsError(
        defaultApiErrorMessage(
          m.agent_failed_to_create_agent({}, { locale: getLocale() }),
          response,
          error
        )
      );
    }
    const message = defaultApiErrorMessage(
      m.agent_failed_to_create_agent({}, { locale: getLocale() }),
      response,
      error
    );
    const missingDefault =
      response.status === 400 &&
      !params.agent.provider?.trim() &&
      message.includes("agent provider is required;");
    throw new AgentApiError(
      missingDefault ? m.agent_create_model_required({}, { locale: getLocale() }) : message,
      response.status
    );
  }

  return requireResponseData(
    data,
    response,
    m.agent_failed_to_create_agent({}, { locale: getLocale() })
  );
}

export async function updateAgent(
  name: string,
  params: UpdateAgentParams,
  signal?: AbortSignal,
  profile?: string
): Promise<AgentResponse> {
  const { data, error, response } = await apiClient.PUT("/api/agents/{name}", {
    params: { path: { name }, query: profile ? { profile } : undefined },
    body: params,
    signal,
  });

  if (apiRequestFailed(response, error)) {
    if (response.status === 409) {
      throw new AgentDigestConflictError(
        composeAgentApiErrorMessage(
          m.agent_failed_to_update_agent_name({ name }, { locale: getLocale() }),
          response,
          error
        )
      );
    }
    throw new AgentApiError(
      composeAgentApiErrorMessage(
        m.agent_failed_to_update_agent_name({ name }, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }

  return requireResponseData(
    data,
    response,
    m.agent_failed_to_update_agent_name({ name }, { locale: getLocale() })
  );
}

export async function deleteAgent(
  name: string,
  workspace?: string | null,
  signal?: AbortSignal,
  profile?: string
): Promise<DeleteAgentResponse> {
  const { data, error, response } = await apiClient.DELETE("/api/agents/{name}", {
    params: {
      path: { name },
      query: { ...agentWorkspaceQuery(workspace), ...(profile ? { profile } : {}) },
    },
    signal,
  });

  if (apiRequestFailed(response, error)) {
    if (response.status === 404) {
      throw new AgentApiError(m.agent_agent_not_found_name({ name }, { locale: getLocale() }), 404);
    }
    throw new AgentApiError(
      defaultApiErrorMessage(
        m.agent_failed_to_delete_agent_name({ name }, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }

  return requireResponseData(
    data,
    response,
    m.agent_failed_to_delete_agent_name({ name }, { locale: getLocale() })
  );
}

export async function duplicateAgent(
  sourceName: string,
  params: DuplicateAgentParams,
  signal?: AbortSignal,
  profile?: string
): Promise<AgentResponse> {
  const { data, error, response } = await apiClient.POST("/api/agents/{name}/duplicate", {
    params: { path: { name: sourceName }, query: profile ? { profile } : undefined },
    body: params,
    signal,
  });

  if (apiRequestFailed(response, error)) {
    if (response.status === 409) {
      throw new AgentTargetExistsError(
        composeAgentApiErrorMessage(
          m.agent_failed_to_duplicate_agent_source_name(
            { source_name: sourceName },
            { locale: getLocale() }
          ),
          response,
          error
        )
      );
    }
    throw new AgentApiError(
      composeAgentApiErrorMessage(
        m.agent_failed_to_duplicate_agent_source_name(
          { source_name: sourceName },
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
    m.agent_failed_to_duplicate_agent_source_name(
      { source_name: sourceName },
      { locale: getLocale() }
    )
  );
}

export function agentWorkspaceQuery(workspace?: string | null): { workspace: string } | undefined {
  const trimmed = workspace?.trim();
  return trimmed ? { workspace: trimmed } : undefined;
}
