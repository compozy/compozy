import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import {
  apiClient,
  apiRequestFailed,
  defaultApiErrorMessage,
  requireResponseData,
} from "@/lib/api-client";

import type { ProfileMutationScopeParams } from "@/systems/profiles";
import { LoopsApiError } from "./loops-api-errors";
import type {
  LoopAnnotation,
  LoopAnnotationsUpdateRequest,
  LoopConfigSnapshot,
  LoopConfigUpdateRequest,
} from "../types";

export async function getLoopConfig(
  workspaceId: string,
  name: string,
  signal?: AbortSignal,
  scope: ProfileMutationScopeParams = { profile: "default" }
): Promise<LoopConfigSnapshot> {
  const { data, error, response } = await apiClient.GET(
    "/api/workspaces/{workspace_id}/loops/{name}/config",
    {
      params: { path: { workspace_id: workspaceId, name }, query: scope },
      signal,
    }
  );

  if (apiRequestFailed(response, error)) {
    if (response.status === 404) {
      throw new LoopsApiError(m.loops_loop_not_found_name({ name }, { locale: getLocale() }), 404);
    }
    throw new LoopsApiError(
      defaultApiErrorMessage(
        m.loops_failed_to_fetch_config_for_loop_name({ name }, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }

  const payload = requireResponseData(
    data,
    response,
    m.loops_failed_to_fetch_config_for_loop_name({ name }, { locale: getLocale() })
  );
  return { config: payload.config ?? null, effectiveConfig: payload.effective_config };
}

export async function putLoopConfig(
  workspaceId: string,
  name: string,
  body: LoopConfigUpdateRequest,
  signal?: AbortSignal,
  scope: ProfileMutationScopeParams = { profile: "default" }
): Promise<LoopConfigSnapshot> {
  const { data, error, response } = await apiClient.PUT(
    "/api/workspaces/{workspace_id}/loops/{name}/config",
    {
      params: { path: { workspace_id: workspaceId, name }, query: scope },
      body,
      signal,
    }
  );

  if (apiRequestFailed(response, error)) {
    if (response.status === 404)
      throw new LoopsApiError(m.loops_loop_not_found_name({ name }, { locale: getLocale() }), 404);
    throw new LoopsApiError(
      defaultApiErrorMessage(
        m.loops_failed_to_update_config_for_loop_name({ name }, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }

  const payload = requireResponseData(
    data,
    response,
    m.loops_failed_to_update_config_for_loop_name({ name }, { locale: getLocale() })
  );
  return { config: payload.config ?? null, effectiveConfig: payload.effective_config };
}

export async function getLoopAnnotations(
  workspaceId: string,
  name: string,
  signal?: AbortSignal,
  scope: ProfileMutationScopeParams = { profile: "default" }
): Promise<LoopAnnotation[]> {
  const { data, error, response } = await apiClient.GET(
    "/api/workspaces/{workspace_id}/loops/{name}/annotations",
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
        m.loops_failed_to_fetch_annotations_for_loop_name({ name }, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }

  return requireResponseData(
    data,
    response,
    m.loops_failed_to_fetch_annotations_for_loop_name({ name }, { locale: getLocale() })
  ).annotations;
}

export async function putLoopAnnotations(
  workspaceId: string,
  name: string,
  body: LoopAnnotationsUpdateRequest,
  signal?: AbortSignal,
  scope: ProfileMutationScopeParams = { profile: "default" }
): Promise<LoopAnnotation[]> {
  const { data, error, response } = await apiClient.PUT(
    "/api/workspaces/{workspace_id}/loops/{name}/annotations",
    {
      params: { path: { workspace_id: workspaceId, name }, query: scope },
      body,
      signal,
    }
  );

  if (apiRequestFailed(response, error)) {
    if (response.status === 404)
      throw new LoopsApiError(m.loops_loop_not_found_name({ name }, { locale: getLocale() }), 404);
    throw new LoopsApiError(
      defaultApiErrorMessage(
        m.loops_failed_to_save_annotations_for_loop_name({ name }, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }

  return requireResponseData(
    data,
    response,
    m.loops_failed_to_save_annotations_for_loop_name({ name }, { locale: getLocale() })
  ).annotations;
}
