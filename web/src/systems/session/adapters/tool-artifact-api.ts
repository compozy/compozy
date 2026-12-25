import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_api";
import type { ComputerId } from "@/lib/computer-scope";
import {
  apiClientFor,
  apiRequestFailed,
  defaultApiErrorMessage,
  requireResponseData,
} from "@/lib/api-client";

import type { ToolArtifactPage } from "../types";
import { sessionWorkspacePath } from "./session-workspace-path";

const TOOL_ARTIFACT_URI_PATTERN = /^compozy:\/\/tool-artifacts\/(art_[a-f0-9]{64})$/;

export class ToolArtifactApiError extends Error {
  constructor(
    message: string,
    public readonly statusCode?: number
  ) {
    super(message);
    this.name = "ToolArtifactApiError";
  }
}

function artifactIDFromURI(uri: string): string {
  const match = TOOL_ARTIFACT_URI_PATTERN.exec(uri);
  if (!match?.[1]) {
    throw new ToolArtifactApiError(
      m.session_api_invalid_retained_result_reference({}, { locale: getLocale() })
    );
  }
  return match[1];
}

export async function fetchToolArtifactPage(
  workspaceId: string,
  artifactURI: string,
  offset: number,
  limit: number,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<ToolArtifactPage> {
  const artifactID = artifactIDFromURI(artifactURI);
  const { data, error, response } = await apiClientFor(computerId).GET(
    "/api/workspaces/{workspace_id}/tool-artifacts/{artifact_id}",
    {
      params: {
        path: { workspace_id: sessionWorkspacePath(workspaceId), artifact_id: artifactID },
        query: { offset, limit },
      },
      signal,
    }
  );
  if (apiRequestFailed(response, error)) {
    const message =
      response.status === 404
        ? m.session_api_this_retained_result_is_no_longer_available({}, { locale: getLocale() })
        : defaultApiErrorMessage(
            m.session_api_couldnt_load_the_retained_result({}, { locale: getLocale() }),
            response,
            error
          );
    throw new ToolArtifactApiError(message, response.status);
  }
  return requireResponseData(
    data,
    response,
    m.session_api_couldnt_load_the_retained_result({}, { locale: getLocale() })
  );
}
