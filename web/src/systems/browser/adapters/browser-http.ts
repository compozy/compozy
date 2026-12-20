import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/browser";
import { computerApiBaseUrl, computerApiPath, daemonFetch } from "@/lib/api-client";
import type { OperationResponse } from "@/lib/api-contract";
import { isAutoComputerId } from "@/lib/computer-scope";
import type { BrowserCloseReason, BrowserScope } from "../types";

export class BrowserApiError extends Error {
  constructor(
    message: string,
    readonly status: number,
    readonly code: string,
    readonly remediation?: string,
    readonly reason?: BrowserCloseReason,
    readonly clearResult?: OperationResponse<"browserProfileClear", 200>
  ) {
    super(message);
    this.name = "BrowserApiError";
  }
}

export function segment(id: string) {
  if (!id?.trim() || id === "." || id === "..")
    throw new BrowserApiError(
      m.browser_select_a_browser_resource({}, { locale: getLocale() }),
      400,
      "invalid_request"
    );
  return encodeURIComponent(id);
}

type Params = Record<string, string | number | boolean | undefined>;
type Options = {
  method?: "POST" | "PUT" | "DELETE";
  body?: unknown;
  params?: Params;
  signal?: AbortSignal;
};
export function browserPath(scope: BrowserScope, path: string, params?: Params) {
  if (isAutoComputerId(scope.computerId))
    throw new BrowserApiError(
      m.browser_select_a_computer({}, { locale: getLocale() }),
      400,
      "invalid_request"
    );
  const root = path.startsWith("/api/")
    ? ""
    : "/api/workspaces/" + (scope.workspaceId === "@user" ? "@user" : segment(scope.workspaceId));
  const query = new URLSearchParams();
  for (const [key, value] of Object.entries({ ...params, profile: scope.profile })) {
    if (value !== undefined && value !== "") query.set(key, String(value));
  }
  return root + path + (query.size ? "?" + query.toString() : "");
}

export function browserStreamUrl(scope: BrowserScope, tabId: string, ticket: string) {
  const path = browserPath(scope, "/browsers/" + segment(tabId) + "/stream", { ticket });
  const url = new URL(
    computerApiPath(scope.computerId, path),
    computerApiBaseUrl(scope.computerId)
  );
  url.protocol = url.protocol === "https:" ? "wss:" : "ws:";
  return url.href;
}

async function failure(response: Response) {
  const data = await response.json().catch(() => null);
  const error = data?.error ?? data;
  const message = typeof error === "string" ? error : error?.message;
  return new BrowserApiError(
    typeof message === "string"
      ? message
      : m.browser_the_browser_request_failed({}, { locale: getLocale() }),
    response.status,
    String(error?.code ?? data?.code ?? "browser_failed"),
    error?.remediation_command,
    error?.reason,
    error?.clear_result ?? undefined
  );
}

async function request(
  scope: BrowserScope,
  path: string,
  { method, body, params, signal }: Options
) {
  const url = computerApiBaseUrl(scope.computerId) + browserPath(scope, path, params);
  const payload =
    body instanceof FormData ? body : body === undefined ? undefined : JSON.stringify(body);
  const response = await daemonFetch(url, {
    signal,
    method,
    body: payload,
    headers: typeof payload === "string" ? { "Content-Type": "application/json" } : undefined,
  });
  if (!response.ok) throw await failure(response);
  return response;
}

export async function json<T>(scope: BrowserScope, path: string, options: Options): Promise<T> {
  const response = await request(scope, path, options);
  const value: unknown = await response.json().catch(() => null);
  if (!value || typeof value !== "object" || Array.isArray(value)) {
    throw new BrowserApiError(
      m.browser_the_daemon_returned_an_invalid_browser_response({}, { locale: getLocale() }),
      response.status,
      "invalid_response"
    );
  }
  return value as T;
}

export async function binary(scope: BrowserScope, path: string, options: Options) {
  return (await request(scope, path, options)).blob();
}
