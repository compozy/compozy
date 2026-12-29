import { parseStreamPayload } from "@compozy/client-core";

import { ComputerApiError, toComputerApiError } from "./api-error";
import type { SessionRef } from "./sessions";

/** HTTP calls to a computer. Every failure is a `ComputerApiError`. */
export interface ComputerCalls {
  call(computerId: string, path: string, init?: RequestInit): Promise<Response>;
  /** Reads a JSON answer. */
  read<T>(computerId: string, path: string, init?: RequestInit): Promise<T>;
}

export function sessionPath(ref: SessionRef): string {
  return `/api/workspaces/${encodeURIComponent(ref.workspaceId)}/sessions/${encodeURIComponent(ref.sessionId)}`;
}

/** Adds a query string. A list repeats its parameter for each value. */
export function withQuery(path: string, query: Record<string, string | readonly string[]>): string {
  const params = new URLSearchParams();
  for (const [name, value] of Object.entries(query)) {
    for (const item of typeof value === "string" ? [value] : value) params.append(name, item);
  }
  const search = params.toString();
  return search ? `${path}?${search}` : path;
}

/** A request with a JSON body. */
export function jsonRequest(
  method: "POST" | "PUT" | "PATCH",
  body: unknown,
  headers?: Record<string, string>
): RequestInit {
  return {
    method,
    headers: { "Content-Type": "application/json", ...headers },
    body: JSON.stringify(body),
  };
}

/** A POST with a JSON body. */
export function jsonPost(body: unknown, headers?: Record<string, string>): RequestInit {
  return jsonRequest("POST", body, headers);
}

async function refusal(response: Response): Promise<ComputerApiError> {
  const body = parseStreamPayload<{
    code?: string;
    field?: string;
    details?: { field?: string };
    fields?: Record<string, string>;
    error?: string;
    message?: string;
    provider_error?: string;
    approval_status?: string;
    edited?: boolean;
    decided_by?: string;
    diagnostic?: { code?: string } | null;
  }>(await response.text().catch(() => ""));
  return new ComputerApiError({
    status: response.status,
    field: body?.field ?? body?.details?.field ?? Object.keys(body?.fields ?? {})[0],
    code:
      body?.code ??
      body?.diagnostic?.code ??
      (body?.error &&
      [
        "approval_terminal",
        "cannot_defer_secrets",
        "approval_no_longer_valid",
        "approval_not_found",
        "operation_not_found",
        "approval_edit_not_allowed",
      ].includes(body.error)
        ? body.error
        : null),
    terminalApproval:
      response.status === 409 && body?.error === "approval_terminal" && body.approval_status
        ? {
            approval_status: body.approval_status,
            edited: body.edited,
            decided_by: body.decided_by,
          }
        : undefined,
    message: body?.message ?? body?.error,
    providerError: body?.provider_error ?? null,
  });
}

export function createComputerCalls(
  fetchFor: (computerId: string) => typeof fetch,
  reportFailure?: (computerId: string, code: string) => void
): ComputerCalls {
  async function call(computerId: string, path: string, init?: RequestInit): Promise<Response> {
    try {
      const response = await fetchFor(computerId)(path, init);
      if (!response.ok) throw await refusal(response);
      return response;
    } catch (cause) {
      const error = toComputerApiError(cause);
      if (error.code) reportFailure?.(computerId, error.code);
      throw error;
    }
  }

  return {
    call,
    async read<T>(computerId: string, path: string, init?: RequestInit): Promise<T> {
      const response = await call(computerId, path, init);
      return (await response.json()) as T;
    },
  };
}
