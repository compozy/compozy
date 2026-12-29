import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/shell_core";
import * as settings from "@compozy/i18n/messages/settings_forms";
import { apiClientFor, apiRequestFailed, requireResponseData } from "@/lib/api-client";
import type { OperationResponse } from "@/lib/api-contract";
import type { ComputerId } from "@/lib/computer-scope";
import { settingsApiErrorFromResponse } from "./settings-api-error";

export type ProjectDeclaration = OperationResponse<
  "listProjectDeclarations",
  200
>["declarations"][number];

export async function listProjectDeclarations(
  computerId: ComputerId,
  workspaceId: string | null,
  profile: string,
  signal: AbortSignal
) {
  const fallback = m.shell_core_read_approvals({}, { locale: getLocale() });
  if (!workspaceId || !profile) throw new Error(fallback);
  const { data, error, response } = await apiClientFor(computerId).GET(
    "/api/settings/project-declarations",
    {
      params: { query: { workspace_id: workspaceId, profile } },
      signal,
    }
  );
  if (apiRequestFailed(response, error))
    throw settingsApiErrorFromResponse(fallback, response, error);
  return requireResponseData(data, response, fallback);
}

export interface ProjectApprovalChange {
  computerId: ComputerId;
  workspaceId: string;
  profile: string;
  declaration: ProjectDeclaration;
}

export async function changeProjectApproval({
  computerId,
  workspaceId,
  profile,
  declaration,
}: ProjectApprovalChange) {
  const client = apiClientFor(computerId);
  const endpoint = "/api/settings/project-declarations/{id}/approval";
  const path = { id: declaration.id };
  const query = { workspace_id: workspaceId, profile };
  const fallback = settings.settings_forms_approval_error({}, { locale: getLocale() });
  if (!workspaceId || !profile) throw new Error(fallback);
  const { data, error, response } =
    declaration.state === "approved"
      ? await client.DELETE(endpoint, { params: { path, query } })
      : await client.PUT(endpoint, {
          params: { path },
          body: { ...query, digest: declaration.digest },
        });
  if (apiRequestFailed(response, error))
    throw settingsApiErrorFromResponse(fallback, response, error);
  return requireResponseData(data, response, fallback);
}
