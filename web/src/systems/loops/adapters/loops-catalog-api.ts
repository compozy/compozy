import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import {
  apiClient,
  apiRequestFailed,
  defaultApiErrorMessage,
  requireResponseData,
} from "@/lib/api-client";

import type { ProfileMutationScopeParams } from "@/systems/profiles";
import { LoopsApiError, LoopValidationError, normalizeOptionalText } from "./loops-api-errors";
import type {
  CreateLoopRequest,
  LoopCatalogFilter,
  LoopDetail,
  LoopsListResponse,
  PatchLoopRequest,
  ValidateLoopRequest,
  ValidateLoopResult,
} from "../types";

function normalizeLoopCatalogFilter(filters: LoopCatalogFilter = {}): LoopCatalogFilter {
  return {
    q: normalizeOptionalText(filters.q),
    kind: filters.kind,
    category: normalizeOptionalText(filters.category),
    status: filters.status,
    sort: filters.sort,
    cursor: normalizeOptionalText(filters.cursor),
    limit: filters.limit,
    profile: normalizeOptionalText(filters.profile),
    all_profiles: filters.all_profiles,
  };
}

export async function listLoops(
  workspaceId: string,
  filters: LoopCatalogFilter = {},
  signal?: AbortSignal
): Promise<LoopsListResponse> {
  const { data, error, response } = await apiClient.GET("/api/workspaces/{workspace_id}/loops", {
    params: {
      path: { workspace_id: workspaceId },
      query: normalizeLoopCatalogFilter(filters),
    },
    signal,
  });

  if (apiRequestFailed(response, error)) {
    throw new LoopsApiError(
      defaultApiErrorMessage(
        m.loops_failed_to_fetch_loops({}, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }

  return requireResponseData(
    data,
    response,
    m.loops_failed_to_fetch_loops({}, { locale: getLocale() })
  );
}

export async function getLoop(
  workspaceId: string,
  name: string,
  signal?: AbortSignal,
  scope: ProfileMutationScopeParams = { profile: "default" }
): Promise<LoopDetail> {
  const { data, error, response } = await apiClient.GET(
    "/api/workspaces/{workspace_id}/loops/{name}",
    {
      params: { path: { workspace_id: workspaceId, name }, query: scope },
      signal,
    }
  );

  if (apiRequestFailed(response, error)) {
    if (response.status === 404)
      throw new LoopsApiError(m.loops_loop_not_found_name({ name }, { locale: getLocale() }), 404);
    throw new LoopsApiError(
      defaultApiErrorMessage(
        m.loops_failed_to_fetch_loop_name({ name }, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }

  return requireResponseData(
    data,
    response,
    m.loops_failed_to_fetch_loop_name({ name }, { locale: getLocale() })
  ).loop;
}

export async function createLoop(
  workspaceId: string,
  body: CreateLoopRequest,
  signal?: AbortSignal,
  scope: ProfileMutationScopeParams = { profile: "default" }
): Promise<LoopDetail> {
  const { data, error, response } = await apiClient.POST("/api/workspaces/{workspace_id}/loops", {
    params: { path: { workspace_id: workspaceId }, query: scope },
    body,
    signal,
  });

  if (apiRequestFailed(response, error)) {
    if (response.status === 409) {
      throw new LoopsApiError(
        defaultApiErrorMessage(
          m.loops_loop_already_exists({}, { locale: getLocale() }),
          response,
          error
        ),
        409
      );
    }
    throw new LoopsApiError(
      defaultApiErrorMessage(
        m.loops_failed_to_create_loop({}, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }

  return requireResponseData(
    data,
    response,
    m.loops_failed_to_create_loop({}, { locale: getLocale() })
  ).loop;
}

function isValidationResult(value: unknown): value is ValidateLoopResult {
  return typeof value === "object" && value !== null && "valid" in value;
}

export async function patchLoop(
  workspaceId: string,
  name: string,
  body: PatchLoopRequest,
  signal?: AbortSignal,
  scope: ProfileMutationScopeParams = { profile: "default" }
): Promise<LoopDetail> {
  const { data, error, response } = await apiClient.PATCH(
    "/api/workspaces/{workspace_id}/loops/{name}",
    {
      params: { path: { workspace_id: workspaceId, name }, query: scope },
      body,
      signal,
    }
  );

  if (apiRequestFailed(response, error)) {
    if (response.status === 404)
      throw new LoopsApiError(m.loops_loop_not_found_name({ name }, { locale: getLocale() }), 404);
    if (response.status === 409) {
      throw new LoopsApiError(
        defaultApiErrorMessage(
          m.loops_loop_name_was_modified_by_another_editor({ name }, { locale: getLocale() }),
          response,
          error
        ),
        409
      );
    }
    if (response.status === 422 && isValidationResult(error)) {
      const count = error.errors?.length ?? 0;
      throw new LoopValidationError(
        m.loops_publish_rejected_name_has_count_lint_issue_value(
          {
            name,
            count,
            value: count === 1 ? "" : "s",
          },
          { locale: getLocale() }
        ),
        error
      );
    }
    throw new LoopsApiError(
      defaultApiErrorMessage(
        m.loops_failed_to_publish_loop_name({ name }, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }

  return requireResponseData(
    data,
    response,
    m.loops_failed_to_publish_loop_name({ name }, { locale: getLocale() })
  ).loop;
}

export async function deleteLoop(
  workspaceId: string,
  name: string,
  signal?: AbortSignal,
  scope: ProfileMutationScopeParams = { profile: "default" }
): Promise<void> {
  const { error, response } = await apiClient.DELETE(
    "/api/workspaces/{workspace_id}/loops/{name}",
    {
      params: { path: { workspace_id: workspaceId, name }, query: scope },
      signal,
    }
  );

  if (apiRequestFailed(response, error)) {
    if (response.status === 404)
      throw new LoopsApiError(m.loops_loop_not_found_name({ name }, { locale: getLocale() }), 404);
    throw new LoopsApiError(
      defaultApiErrorMessage(
        m.loops_failed_to_delete_loop_name({ name }, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }
}

export async function validateLoop(
  workspaceId: string,
  name: string,
  body: ValidateLoopRequest,
  signal?: AbortSignal,
  scope: ProfileMutationScopeParams = { profile: "default" }
): Promise<ValidateLoopResult> {
  const { data, error, response } = await apiClient.POST(
    "/api/workspaces/{workspace_id}/loops/{name}/validate",
    {
      params: { path: { workspace_id: workspaceId, name }, query: scope },
      body,
      signal,
    }
  );

  if (response.status === 422 && isValidationResult(error)) return error;
  if (apiRequestFailed(response, error)) {
    if (response.status === 404)
      throw new LoopsApiError(m.loops_loop_not_found_name({ name }, { locale: getLocale() }), 404);
    throw new LoopsApiError(
      defaultApiErrorMessage(
        m.loops_failed_to_validate_loop_name({ name }, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }

  return requireResponseData(
    data,
    response,
    m.loops_failed_to_validate_loop_name({ name }, { locale: getLocale() })
  );
}
