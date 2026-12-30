import type { components } from "@compozy/client";
import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_api";
import {
  apiClientFor,
  apiRequestFailed,
  requireResponseData,
  type ComputerId,
} from "@/lib/api-client";
import type { ComponentToolApprovalStatus } from "./session-component-api";

export interface HeldActionScope {
  computerId: ComputerId;
  profile: string;
  workspaceId: string;
  sessionId: string;
}

export type HeldActionDecision = components["schemas"]["ResolveToolApprovalRequest"];
type ApprovalProblem = components["schemas"]["CmdPaletteError"];

export class HeldActionError extends Error {
  constructor(
    readonly status: number,
    readonly problem: ApprovalProblem | undefined,
    fallback: string
  ) {
    super(fallback);
    this.name = "HeldActionError";
  }
}

export async function fetchHeldActions(
  scope: HeldActionScope,
  signal?: AbortSignal
): Promise<components["schemas"]["ToolApprovalListResponse"]> {
  const { data, error, response } = await apiClientFor(scope.computerId).GET(
    "/api/tools/approvals",
    {
      params: { query: { profile: scope.profile, session_id: scope.sessionId, state: "pending" } },
      signal,
    }
  );
  const fallback = m.session_api_failed_to_load_approval({}, { locale: getLocale() });
  if (apiRequestFailed(response, error))
    throw new HeldActionError(response.status, error, fallback);
  return requireResponseData(data, response, fallback);
}

export async function decideHeldAction(
  scope: HeldActionScope,
  id: string,
  body: HeldActionDecision
): Promise<ComponentToolApprovalStatus> {
  const { data, error, response } = await apiClientFor(scope.computerId).POST(
    "/api/tools/approvals/{id}/resolve",
    {
      params: { path: { id }, query: { profile: scope.profile } },
      body,
    }
  );
  const fallback = m.session_api_failed_to_record_approval_decision({}, { locale: getLocale() });
  if (apiRequestFailed(response, error))
    throw new HeldActionError(response.status, error, fallback);
  return requireResponseData(data, response, fallback);
}
