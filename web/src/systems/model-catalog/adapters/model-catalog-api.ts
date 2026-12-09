import type { ComputerId } from "@/lib/computer-scope";
import {
  apiClientFor,
  apiClient,
  apiRequestFailed,
  defaultApiErrorMessage,
  requireResponseData,
} from "@/lib/api-client";

import type {
  AllModelsListResponse,
  AllModelsQuery,
  AllModelsRefreshInput,
  AllModelsRefreshResponse,
  ModelCatalogScope,
  ProviderModelsListResponse,
  ProviderModelsQuery,
  ProviderModelsRefreshInput,
  ProviderModelsRefreshResponse,
  ProviderModelStatusResponse,
  ProviderModelSourceStatus,
} from "../types";

export class ModelCatalogApiError extends Error {
  /** Client-side observation time, comparable to Query's successful-read timestamp. */
  readonly observedAt = Date.now();

  constructor(
    message: string,
    public readonly status: number,
    public readonly sources: ProviderModelSourceStatus[] = []
  ) {
    super(message);
    this.name = "ModelCatalogApiError";
  }
}

export async function listProviderModels(
  input: ProviderModelsQuery,
  signal?: AbortSignal
): Promise<ProviderModelsListResponse> {
  const providerId = input.providerId.trim();
  if (providerId.length === 0) {
    throw new ModelCatalogApiError("provider_id is required", 400);
  }
  const query = buildListQuery(input);
  const { data, error, response } = await apiClient.GET(
    "/api/model-catalog/providers/{provider_id}/models",
    {
      params: { path: { provider_id: providerId }, query },
      signal,
    }
  );
  if (apiRequestFailed(response, error)) {
    throw new ModelCatalogApiError(
      defaultApiErrorMessage(`Failed to load models for "${providerId}"`, response, error),
      response.status
    );
  }
  return requireResponseData(data, response, `Failed to load models for "${providerId}"`);
}

export async function listAllModels(
  input: AllModelsQuery,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<AllModelsListResponse> {
  const query = buildAllModelsQuery(input);
  const { data, error, response } = await apiClientFor(computerId).GET(
    "/api/model-catalog/models",
    {
      params: { query },
      signal,
    }
  );
  if (apiRequestFailed(response, error)) {
    throw new ModelCatalogApiError(
      defaultApiErrorMessage("Failed to load the model catalog", response, error),
      response.status
    );
  }
  return requireResponseData(data, response, "Failed to load the model catalog");
}

export async function refreshAllModels(
  input: AllModelsRefreshInput,
  signal?: AbortSignal,
  computerId?: ComputerId,
  scope?: ModelCatalogScope
): Promise<AllModelsRefreshResponse> {
  const body = buildAllModelsRefreshBody(input);
  const { data, error, response } = await apiClientFor(computerId).POST(
    "/api/model-catalog/models/refresh",
    {
      body,
      signal,
      ...modelCatalogScopeQuery(scope),
    }
  );
  if (apiRequestFailed(response, error)) {
    throw new ModelCatalogApiError(
      "Could not refresh the model list. Try again.",
      response.status,
      error && "sources" in error ? error.sources : []
    );
  }
  return requireResponseData(data, response, "Failed to refresh the model catalog");
}

export async function getModelSourceStatus(
  signal?: AbortSignal,
  computerId?: ComputerId,
  scope?: ModelCatalogScope
): Promise<ProviderModelStatusResponse> {
  const { data, error, response } = await apiClientFor(computerId).GET(
    "/api/model-catalog/sources/status",
    {
      signal,
      ...modelCatalogScopeQuery(scope),
    }
  );
  if (apiRequestFailed(response, error)) {
    throw new ModelCatalogApiError("Could not load model list status. Try again.", response.status);
  }
  return requireResponseData(data, response, "Could not load model list status. Try again.");
}

export async function getProviderModelStatus(
  providerId: string,
  signal?: AbortSignal
): Promise<ProviderModelStatusResponse> {
  const trimmed = providerId.trim();
  if (trimmed.length === 0) {
    throw new ModelCatalogApiError("provider_id is required", 400);
  }
  const { data, error, response } = await apiClient.GET(
    "/api/model-catalog/providers/{provider_id}/models/status",
    {
      params: { path: { provider_id: trimmed } },
      signal,
    }
  );
  if (apiRequestFailed(response, error)) {
    throw new ModelCatalogApiError(
      defaultApiErrorMessage(
        `Failed to load model source status for "${trimmed}"`,
        response,
        error
      ),
      response.status
    );
  }
  return requireResponseData(data, response, `Failed to load model source status for "${trimmed}"`);
}

export async function refreshProviderModels(
  input: ProviderModelsRefreshInput,
  signal?: AbortSignal
): Promise<ProviderModelsRefreshResponse> {
  const providerId = input.providerId.trim();
  if (providerId.length === 0) {
    throw new ModelCatalogApiError("provider_id is required", 400);
  }
  const body = buildRefreshBody(input);
  const { data, error, response } = await apiClient.POST(
    "/api/model-catalog/providers/{provider_id}/models/refresh",
    {
      params: { path: { provider_id: providerId } },
      body,
      signal,
    }
  );
  if (apiRequestFailed(response, error)) {
    throw new ModelCatalogApiError(
      "Could not refresh the model list. Try again.",
      response.status,
      error && "sources" in error ? error.sources : []
    );
  }
  return requireResponseData(data, response, `Failed to refresh models for "${providerId}"`);
}

function buildListQuery(input: ProviderModelsQuery): {
  source_id?: string;
  include_stale?: boolean;
  view?: "curated" | "all";
} {
  const query: { source_id?: string; include_stale?: boolean; view?: "curated" | "all" } = {};
  const sourceId = input.sourceId?.trim();
  if (sourceId) {
    query.source_id = sourceId;
  }
  if (input.includeStale) {
    query.include_stale = true;
  }
  if (input.view) {
    query.view = input.view;
  }
  return query;
}

function modelCatalogScopeQuery(scope?: ModelCatalogScope) {
  if (!scope) return {};
  const params = new URLSearchParams();
  if (scope.profile) params.set("profile", scope.profile);
  if (scope.workspaceId) params.set("workspace_id", scope.workspaceId);
  return { querySerializer: () => params.toString() };
}

function buildAllModelsQuery(input: AllModelsQuery): {
  provider_id?: string;
  source_id?: string;
  include_stale?: boolean;
  refresh?: boolean;
  view?: "curated" | "all";
  profile?: string;
  workspace_id?: string;
} {
  const query: {
    provider_id?: string;
    source_id?: string;
    include_stale?: boolean;
    refresh?: boolean;
    view?: "curated" | "all";
    profile?: string;
    workspace_id?: string;
  } = {};
  if (input.profile) query.profile = input.profile;
  if (input.workspaceId) query.workspace_id = input.workspaceId;
  const providerId = input.providerId?.trim();
  if (providerId) {
    query.provider_id = providerId;
  }
  const sourceId = input.sourceId?.trim();
  if (sourceId) {
    query.source_id = sourceId;
  }
  if (input.includeStale) {
    query.include_stale = true;
  }
  if (input.refresh) {
    query.refresh = true;
  }
  if (input.view) {
    query.view = input.view;
  }
  return query;
}

function buildAllModelsRefreshBody(input: AllModelsRefreshInput): {
  force?: boolean;
  request_id?: string;
  source_id?: string;
} {
  const body: { force?: boolean; request_id?: string; source_id?: string } = {};
  const sourceId = input.sourceId?.trim();
  if (sourceId) {
    body.source_id = sourceId;
  }
  const requestId = input.requestId?.trim();
  if (requestId) {
    body.request_id = requestId;
  }
  if (input.force) {
    body.force = true;
  }
  return body;
}

function buildRefreshBody(input: ProviderModelsRefreshInput): {
  force?: boolean;
  request_id?: string;
  source_id?: string;
} {
  const body: { force?: boolean; request_id?: string; source_id?: string } = {};
  const sourceId = input.sourceId?.trim();
  if (sourceId) {
    body.source_id = sourceId;
  }
  const requestId = input.requestId?.trim();
  if (requestId) {
    body.request_id = requestId;
  }
  if (input.force) {
    body.force = true;
  }
  return body;
}
