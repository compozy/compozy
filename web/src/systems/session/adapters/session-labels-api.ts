import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_api";
import {
  apiErrorCode,
  clientID,
  computerApiPath,
  daemonFetch,
  defaultApiErrorMessage,
  type ComputerId,
} from "@/lib/api-client";
import { USER_SCOPE_SELECTOR } from "@/systems/workspace/lib/destination";

import type {
  SessionLabelCatalogEditRequest,
  SessionLabelCatalogEditResponse,
  SessionLabelCatalogResponse,
  SessionLabelErrorCode,
  SessionRootLabelsPatchRequest,
  SessionRootLabelsResponse,
} from "../lib/session-labels-types";
import { SessionApiError } from "./session-api-errors";

export interface SessionLabelApiErrorDetail {
  code?: string;
  currentRevision?: string;
  details?: Record<string, string>;
}

export class SessionLabelApiError extends SessionApiError {
  readonly currentRevision: string | null;
  readonly details: Readonly<Record<string, string>>;

  constructor(
    message: string,
    status: number,
    sessionId?: string,
    detail: SessionLabelApiErrorDetail = {}
  ) {
    super(message, status, sessionId, { code: detail.code });
    this.name = "SessionLabelApiError";
    this.currentRevision = detail.currentRevision ?? null;
    this.details = detail.details ?? {};
  }

  get labelCode(): SessionLabelErrorCode | null {
    return (this.code as SessionLabelErrorCode | null) ?? null;
  }

  /** Up to 5 conflicting session ids reported by a `session_label_conflict` refusal. */
  get conflictSessionIds(): string[] {
    const ids: string[] = [];
    for (let index = 1; index <= 5; index++) {
      const value = this.details[`session_${index}`]?.trim();
      if (value) ids.push(value);
    }
    return ids;
  }

  /** Total conflicting roots reported by a `session_label_conflict` refusal. */
  get conflictCount(): number {
    const parsed = Number.parseInt(this.details.count ?? "", 10);
    return Number.isFinite(parsed) && parsed > 0 ? parsed : this.conflictSessionIds.length;
  }
}

export interface SessionLabelCatalogQuery {
  profile?: string;
  archived?: boolean;
  limit?: number;
  cursor?: string;
}

export interface SessionRootLabelsScope {
  workspaceId: string;
  sessionId: string;
  profile?: string;
}

function parseErrorBody(raw: unknown): {
  code?: string;
  message?: string;
  currentRevision?: string;
  details?: Record<string, string>;
} {
  if (!raw || typeof raw !== "object") return {};
  let code = apiErrorCode(raw);
  let message: string | undefined;
  const nestedError = Reflect.get(raw, "error");
  if (nestedError && typeof nestedError === "object" && !Array.isArray(nestedError)) {
    if (!code) {
      const nestedCode = Reflect.get(nestedError, "code");
      if (typeof nestedCode === "string" && nestedCode.trim() !== "") {
        code = nestedCode.trim();
      }
    }
    const nestedMessage = Reflect.get(nestedError, "message");
    if (typeof nestedMessage === "string" && nestedMessage.trim() !== "") {
      message = nestedMessage.trim();
    }
  }
  const rawRev = Reflect.get(raw, "current_revision");
  const currentRevision =
    typeof rawRev === "string" && rawRev.trim() !== "" ? rawRev.trim() : undefined;
  const rawDetails = Reflect.get(raw, "details");
  let details: Record<string, string> | undefined;
  if (rawDetails && typeof rawDetails === "object" && !Array.isArray(rawDetails)) {
    details = {};
    for (const [key, value] of Object.entries(rawDetails)) {
      if (typeof value === "string") details[key] = value;
      else if (typeof value === "number" || typeof value === "boolean")
        details[key] = String(value);
    }
  }
  return { code, message, currentRevision, details };
}

async function decodeJsonResponse<T>(
  response: Response,
  fallback: string,
  sessionId?: string
): Promise<T> {
  const text = await response.text();
  let parsed: unknown;
  if (text.trim() !== "") {
    try {
      parsed = JSON.parse(text);
    } catch {
      parsed = text;
    }
  }
  if (!response.ok) {
    const { code, message, currentRevision, details } = parseErrorBody(parsed);
    throw new SessionLabelApiError(
      message ?? defaultApiErrorMessage(fallback, response, parsed),
      response.status,
      sessionId,
      { code, currentRevision, details }
    );
  }
  if (parsed === undefined || parsed === null || typeof parsed !== "object") {
    throw new SessionLabelApiError(
      m.session_api_fallback_empty_response_status(
        { fallback, status: response.status },
        { locale: getLocale() }
      ),
      response.status,
      sessionId
    );
  }
  return parsed as T;
}

function withQuery(path: string, params: Record<string, string | undefined>): string {
  const search = new URLSearchParams();
  for (const [key, value] of Object.entries(params)) {
    if (value !== undefined && value !== "") search.append(key, value);
  }
  const qs = search.toString();
  return qs ? `${path}?${qs}` : path;
}

function requestHeaders(withJsonBody = false): Record<string, string> {
  return {
    Accept: "application/json",
    "X-Compozy-Client-ID": clientID,
    ...(withJsonBody ? { "Content-Type": "application/json" } : {}),
  };
}

/**
 * True when a remote or older daemon does not expose the Session Labels routes (`_dx.md` §Mixed versions).
 * Distinguishes route-absent 404/405/501 from structured domain errors such as `session_label_not_found`,
 * `profile_not_found`, 403, or 503.
 */
export function isSessionLabelUnsupportedError(error: unknown): boolean {
  if (!(error instanceof SessionLabelApiError)) return false;
  if (error.code && error.code !== "route_not_found") return false;
  return error.status === 404 || error.status === 405 || error.status === 501;
}

export async function fetchSessionLabelCatalog(
  query: SessionLabelCatalogQuery = {},
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<SessionLabelCatalogResponse> {
  const path = withQuery("/api/session-labels", {
    profile: query.profile?.trim() || undefined,
    archived: query.archived ? "true" : undefined,
    limit: query.limit !== undefined ? String(query.limit) : undefined,
    cursor: query.cursor?.trim() || undefined,
  });
  const response = await daemonFetch(computerApiPath(computerId, path), {
    method: "GET",
    headers: requestHeaders(false),
    signal,
  });
  return decodeJsonResponse<SessionLabelCatalogResponse>(
    response,
    m.session_api_failed_to_fetch_session_labels({}, { locale: getLocale() })
  );
}

export async function editSessionLabelCatalog(
  edit: SessionLabelCatalogEditRequest,
  options: { profile?: string } = {},
  computerId?: ComputerId
): Promise<SessionLabelCatalogEditResponse> {
  const path = withQuery("/api/session-labels/edits", {
    profile: options.profile?.trim() || undefined,
  });
  const response = await daemonFetch(computerApiPath(computerId, path), {
    method: "POST",
    headers: requestHeaders(true),
    body: JSON.stringify(edit),
  });
  return decodeJsonResponse<SessionLabelCatalogEditResponse>(
    response,
    m.session_api_failed_to_update_label_catalog({}, { locale: getLocale() })
  );
}

function rootLabelsPath(scope: SessionRootLabelsScope): string {
  const workspace = scope.workspaceId.trim() || USER_SCOPE_SELECTOR;
  return withQuery(
    `/api/workspaces/${encodeURIComponent(workspace)}/sessions/${encodeURIComponent(scope.sessionId)}/labels`,
    { profile: scope.profile?.trim() || undefined }
  );
}

export async function fetchSessionRootLabels(
  scope: SessionRootLabelsScope,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<SessionRootLabelsResponse> {
  const response = await daemonFetch(computerApiPath(computerId, rootLabelsPath(scope)), {
    method: "GET",
    headers: requestHeaders(false),
    signal,
  });
  return decodeJsonResponse<SessionRootLabelsResponse>(
    response,
    m.session_api_failed_to_fetch_session_labels({}, { locale: getLocale() }),
    scope.sessionId
  );
}

export async function patchSessionRootLabels(
  scope: SessionRootLabelsScope,
  body: SessionRootLabelsPatchRequest,
  computerId?: ComputerId
): Promise<SessionRootLabelsResponse> {
  const response = await daemonFetch(computerApiPath(computerId, rootLabelsPath(scope)), {
    method: "PATCH",
    headers: requestHeaders(true),
    body: JSON.stringify(body),
  });
  return decodeJsonResponse<SessionRootLabelsResponse>(
    response,
    m.session_api_failed_to_update_session_labels({}, { locale: getLocale() }),
    scope.sessionId
  );
}
