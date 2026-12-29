import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/browser";
import {
  apiErrorMessage,
  computerApiBaseUrl,
  computerApiPath,
  daemonFetch,
} from "@/lib/api-client";
import { notifyUser } from "@/lib/user-feedback";
import type { OperationResponse } from "@/lib/api-contract";
import { isAutoComputerId, isRemoteComputerId } from "@/lib/computer-scope";
import type { BrowserCloseReason, BrowserScope, BrowserProfileScope } from "../types";

export class BrowserApiError extends Error {
  constructor(
    message: string,
    readonly status: number,
    readonly code: string,
    readonly remediation?: string,
    readonly reason?: BrowserCloseReason,
    readonly clearResult?: OperationResponse<"browserProfileClearForProfile", 200>,
    /** How many pages are awake and how many can be, when the limit refused the request. */
    readonly limit?: { awake?: number; limit: number },
    /** Why the desktop app does not show the page. */
    readonly desktopCause?: string
  ) {
    super(message);
    this.name = "BrowserApiError";
  }
}

/** The browser refused to remove imported logins, and no page opens before it does. */
export const LOGIN_REMOVAL_PENDING = "browser_login_removal_pending";

/** The tab of this request is not open. */
export function isMissingTab(error: Error | null): error is BrowserApiError {
  return error instanceof BrowserApiError && error.code === "browser_tab_not_found";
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
  method?: "POST" | "PUT" | "PATCH" | "DELETE";
  body?: unknown;
  params?: Params;
  signal?: AbortSignal;
  cache?: RequestCache;
  headers?: Record<string, string>;
};
// An empty session names the workspace Browser here, so it must reach the daemon.
const homeFilterPaths = ["/browsers", "/browser-login-requests"];
export function browserPath(
  scope: BrowserProfileScope & { workspaceId?: string },
  path: string,
  params?: Params
) {
  if (isAutoComputerId(scope.computerId))
    throw new BrowserApiError(
      m.browser_select_a_computer({}, { locale: getLocale() }),
      400,
      "invalid_request"
    );
  const aggregate =
    scope.workspaceId === "global" &&
    ["/browsers", "/browser-servers", "/browser-journal", "/browser-journal/facets"].includes(path);
  const root = path.startsWith("/api/")
    ? ""
    : aggregate
      ? "/api"
      : "/api/workspaces/" +
        (scope.workspaceId === "@user" ? "@user" : segment(scope.workspaceId ?? ""));
  const query = new URLSearchParams();
  if (aggregate) query.set("all_workspaces", "true");
  for (const [key, value] of Object.entries({ ...params, profile: scope.profile })) {
    const home = key === "session_id" && homeFilterPaths.includes(path);
    if (value !== undefined && (value !== "" || home)) query.set(key, String(value));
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
  const active = error?.active_runtime;
  const unavailable = error?.code === "browser_desktop_unavailable";
  const desktopMessage =
    error?.cause === "background_unsupported"
      ? m.browser_the_desktop_app_does_not_show_this_profile
      : m.browser_the_desktop_app_could_not_show_this_page;
  const typing =
    error?.code === "browser_operator_typing" &&
    (error.effect_may_have_committed
      ? m.browser_the_operator_started_to_type_so_the_action
      : m.browser_the_operator_is_typing_in_the_app_the);
  const message = typing
    ? typing({}, { locale: getLocale() })
    : unavailable
      ? // The daemon's text tells an agent how to continue.
        desktopMessage({}, { locale: getLocale() })
      : error?.code === "browser_profile_runtime_conflict" &&
          (active === "desktop" || active === "headless")
        ? m.browser_active_profile_runtime({ runtime: active }, { locale: getLocale() })
        : error?.code === LOGIN_REMOVAL_PENDING
          ? m.browser_login_import_removal_pending({}, { locale: getLocale() })
          : apiErrorMessage(data);
  return new BrowserApiError(
    message ?? m.browser_the_browser_request_failed({}, { locale: getLocale() }),
    response.status,
    String(error?.code ?? data?.code ?? "browser_failed"),
    error?.remediation_command,
    error?.reason,
    error?.clear_result ?? undefined,
    typeof error?.limit === "number"
      ? { awake: error.awake ?? undefined, limit: error.limit }
      : undefined,
    unavailable ? error.cause : undefined
  );
}

async function request(
  scope: BrowserProfileScope & { workspaceId?: string },
  path: string,
  { method, body, params, signal, cache, headers }: Options
) {
  const url = computerApiBaseUrl(scope.computerId) + browserPath(scope, path, params);
  const payload =
    body instanceof FormData ? body : body === undefined ? undefined : JSON.stringify(body);
  const response = await daemonFetch(url, {
    signal,
    method,
    cache,
    body: payload,
    headers:
      typeof payload === "string" ? { "Content-Type": "application/json", ...headers } : headers,
  });
  if (
    isRemoteComputerId(scope.computerId) &&
    [404, 405, 501].includes(response.status) &&
    (scope.workspaceId === "global" ||
      path.startsWith("/api/browser-profiles") ||
      path.startsWith("/api/browser-vault-policies") ||
      path === "/api/browser-journal/recent-visits")
  ) {
    const error = await failure(response);
    if (
      error.code === "browser_failed" ||
      (response.status === 404 && error.code === "route_not_remote") ||
      response.status === 501
    ) {
      throw new BrowserApiError(
        m.browser_update_remote_profile_scope({}, { locale: getLocale() }),
        501,
        "browser_scope_unavailable"
      );
    }
    throw error;
  }
  if (!response.ok) throw await failure(response);
  return response;
}

export async function json<T>(
  scope: BrowserProfileScope & { workspaceId?: string },
  path: string,
  options: Options
): Promise<T> {
  const response = await request(scope, path, options);
  const value: unknown = await response.json().catch(() => null);
  if (!value || typeof value !== "object" || Array.isArray(value)) {
    throw new BrowserApiError(
      m.browser_the_daemon_returned_an_invalid_browser_response({}, { locale: getLocale() }),
      response.status,
      "invalid_response"
    );
  }
  if (
    "journal_warning" in value &&
    value.journal_warning &&
    (("closed" in value && value.closed === true) ||
      ("leave" in value && value.leave === "continued"))
  ) {
    notifyUser({
      tone: "warning",
      message: m.browser_close_unrecorded({}, { locale: getLocale() }),
    });
  }
  return value as T;
}

export async function binary(
  scope: BrowserProfileScope & { workspaceId?: string },
  path: string,
  options: Options
) {
  return (await request(scope, path, options)).blob();
}
