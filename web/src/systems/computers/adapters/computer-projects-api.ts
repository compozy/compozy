import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/computers";

import { apiClient, apiRequestFailed, requireResponseData } from "@/lib/api-client";

import type { AddComputerProjectResponse } from "../types";
import { throwComputersError } from "./computers-api";

/** Waits for the clone, which can take minutes. */
export async function addComputerProject(
  computerId: string,
  workspaceId: string
): Promise<AddComputerProjectResponse> {
  const { data, error, response } = await apiClient.POST("/api/computers/{id}/projects", {
    params: { path: { id: computerId } },
    body: { workspace_id: workspaceId },
  });
  if (apiRequestFailed(response, error)) {
    throwComputersError(
      m.computers_failed_to_add_project({}, { locale: getLocale() }),
      response,
      error
    );
  }
  return requireResponseData(
    data,
    response,
    m.computers_failed_to_add_project({}, { locale: getLocale() })
  );
}
