import type { components } from "@compozy/client";
import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_background";
import {
  apiClientFor,
  apiErrorCode,
  apiRequestFailed,
  requireResponseData,
  type ComputerId,
} from "@/lib/api-client";
import { SessionApiError } from "./session-api-errors";

export type ExternalOperation = components["schemas"]["ExternalOperation"];
export interface OperationScope {
  computerId: ComputerId;
  instanceId: string;
  profile: string;
}

export async function fetchUncertainOperations(
  scope: OperationScope,
  signal?: AbortSignal
): Promise<components["schemas"]["AgentInstanceOperationsResponse"]> {
  const { data, response, error } = await apiClientFor(scope.computerId).GET(
    "/api/agent-instances/{id}/operations",
    {
      params: {
        path: { id: scope.instanceId },
        query: { profile: scope.profile, state: "uncertain" },
      },
      signal,
    }
  );
  const message = m.session_background_uncertain_unavailable({}, { locale: getLocale() });
  if (apiRequestFailed(response, error))
    throw new SessionApiError(message, response.status, undefined, {
      code: apiErrorCode(error) ?? undefined,
    });
  return requireResponseData(data, response, message);
}

export async function resolveUncertainOperation(
  scope: OperationScope,
  operationId: string,
  sent: boolean
): Promise<ExternalOperation> {
  const { data, response, error } = await apiClientFor(scope.computerId).POST(
    "/api/agent-instances/{id}/operations/{operation_id}/resolve",
    {
      params: {
        path: { id: scope.instanceId, operation_id: operationId },
        query: { profile: scope.profile },
      },
      body: { sent },
    }
  );
  const message = m.session_background_uncertain_failed({}, { locale: getLocale() });
  if (apiRequestFailed(response, error))
    throw new SessionApiError(message, response.status, undefined, {
      code: apiErrorCode(error) ?? undefined,
    });
  return requireResponseData(data, response, message);
}
