import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_api";
import {
  apiClient,
  apiClientFor,
  apiRequestFailed,
  defaultApiErrorMessage,
  requireResponseData,
} from "@/lib/api-client";

import type { ComputerId } from "@/lib/computer-scope";
import type { SessionAttachment } from "../types";
import { sessionWorkspacePath } from "./session-workspace-path";

export class SessionAttachmentApiError extends Error {
  constructor(
    message: string,
    public readonly statusCode?: number
  ) {
    super(message);
    this.name = "SessionAttachmentApiError";
  }
}

function throwAttachmentError(response: Response, error: unknown, fallback: string): never {
  throw new SessionAttachmentApiError(
    defaultApiErrorMessage(fallback, response, error),
    response.status
  );
}

/**
 * Multipart upload. openapi-fetch can address the route, but the generated
 * body types the binary field as `string`, so the live File is sent through
 * a FormData `bodySerializer`.
 */
export async function uploadSessionAttachment(
  workspaceId: string,
  sessionId: string,
  file: File,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<SessionAttachment> {
  const { data, error, response } = await apiClientFor(computerId).POST(
    "/api/workspaces/{workspace_id}/sessions/{session_id}/attachments",
    {
      params: {
        path: { workspace_id: sessionWorkspacePath(workspaceId), session_id: sessionId },
      },
      body: { file: file.name },
      bodySerializer: () => {
        const form = new FormData();
        form.append("file", file);
        return form;
      },
      signal,
    }
  );
  if (apiRequestFailed(response, error)) {
    throwAttachmentError(
      response,
      error,
      m.session_api_couldnt_save_the_attachment({}, { locale: getLocale() })
    );
  }
  try {
    return requireResponseData(
      data,
      response,
      m.session_api_couldnt_save_the_attachment({}, { locale: getLocale() })
    ).attachment;
  } catch (error) {
    throw new SessionAttachmentApiError(
      error instanceof Error
        ? error.message
        : m.session_api_couldnt_save_the_attachment({}, { locale: getLocale() }),
      response.status
    );
  }
}

/** Reads a saved file back, so an edited message can stage it again. */
export async function readSessionAttachmentFile(
  workspaceId: string,
  sessionId: string,
  attachment: { id: string; filename: string },
  computerId?: ComputerId
): Promise<File> {
  const { data, error, response } = await apiClientFor(computerId).GET(
    "/api/workspaces/{workspace_id}/sessions/{session_id}/attachments/{attachment_id}/bytes",
    {
      params: {
        path: {
          workspace_id: sessionWorkspacePath(workspaceId),
          session_id: sessionId,
          attachment_id: attachment.id,
        },
      },
      parseAs: "arrayBuffer",
    }
  );
  const fallback = m.session_api_couldnt_read_the_attachment({}, { locale: getLocale() });
  if (apiRequestFailed(response, error)) throwAttachmentError(response, error, fallback);
  return new File([requireResponseData(data, response, fallback)], attachment.filename, {
    type: response.headers.get("Content-Type") ?? "",
  });
}

export async function deleteSessionAttachment(
  workspaceId: string,
  sessionId: string,
  attachmentId: string,
  signal?: AbortSignal
): Promise<void> {
  const { error, response } = await apiClient.DELETE(
    "/api/workspaces/{workspace_id}/sessions/{session_id}/attachments/{attachment_id}",
    {
      params: {
        path: {
          workspace_id: sessionWorkspacePath(workspaceId),
          session_id: sessionId,
          attachment_id: attachmentId,
        },
      },
      signal,
    }
  );
  if (response.status === 204) return;
  if (response.status === 404) return;
  if (apiRequestFailed(response, error)) {
    throwAttachmentError(
      response,
      error,
      m.session_api_couldnt_remove_the_attachment({}, { locale: getLocale() })
    );
  }
}
