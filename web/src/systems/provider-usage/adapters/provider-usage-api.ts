import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_core";
import { apiClient, apiErrorCode, defaultApiErrorMessage } from "@/lib/api-client";

import type {
  ProviderProxyConnectRequest,
  ProviderProxyPatch,
  ProviderProxyStatus,
  ProviderUsageEnvelope,
  ProviderUsageRefreshRequest,
} from "../types";
import { ProviderUsageApiError } from "./provider-usage-error";

// Every request of this system lives in this file. Reads and refresh go
// through the typed client; the stream path feeds the ticketed EventSource.

export const PROVIDER_USAGE_PATH = "/api/provider-usage";

export function providerUsageStreamPath(profile: string): string {
  return `${PROVIDER_USAGE_PATH}/stream?${new URLSearchParams({ profile }).toString()}`;
}

/** The complete names of proxy accounts. Only a local operator gets them from the daemon. */
export interface ProviderUsageReadOptions {
  accountNames?: "full";
}

/**
 * The profile-scoped usage envelope. Reads the daemon cache; never contacts providers. The daemon
 * masks the names of proxy accounts unless the read asks for them.
 */
export async function getProviderUsage(
  profile: string,
  signal?: AbortSignal,
  { accountNames }: ProviderUsageReadOptions = {}
): Promise<ProviderUsageEnvelope> {
  return settle(
    apiClient.GET("/api/provider-usage", {
      params: { query: { profile, account_names: accountNames } },
      signal,
    }),
    isEnvelope,
    signal,
    m.web_core_failed_to_load_provider_usage({}, { locale: getLocale() })
  );
}

/** One provider's row (`tray` is `null` in a filtered read). */
export async function getProviderUsageProvider(
  profile: string,
  providerId: string,
  signal?: AbortSignal
): Promise<ProviderUsageEnvelope> {
  const id = providerId.trim();
  if (id === "") {
    throw new ProviderUsageApiError("provider_id is required", 400, "invalid_request");
  }
  return settle(
    apiClient.GET("/api/provider-usage/providers/{provider_id}", {
      params: { path: { provider_id: id }, query: { profile } },
      signal,
    }),
    isEnvelope,
    signal,
    m.web_core_failed_to_load_usage_for_id({ id }, { locale: getLocale() })
  );
}

/** Asks the daemon to refresh targets; returns the resulting envelope. */
export async function refreshProviderUsage(
  body: ProviderUsageRefreshRequest,
  signal?: AbortSignal
): Promise<ProviderUsageEnvelope> {
  return settle(
    apiClient.POST("/api/provider-usage/refresh", { body, signal }),
    isEnvelope,
    signal,
    m.web_core_couldnt_refresh_provider_usage({}, { locale: getLocale() })
  );
}

/** What the daemon knows about the provider proxy. It does not contact the proxy. */
export async function getProviderProxy(signal?: AbortSignal): Promise<ProviderProxyStatus> {
  return settle(
    apiClient.GET("/api/provider-proxy", { signal }),
    isProxyStatus,
    signal,
    m.web_core_usage_proxy_read_failed({}, { locale: getLocale() })
  );
}

/** Asks the daemon to contact the provider proxy now. It fails while the proxy does not answer. */
export async function checkProviderProxy(signal?: AbortSignal): Promise<ProviderProxyStatus> {
  return settle(
    apiClient.POST("/api/provider-proxy/check", { signal }),
    isProxyStatus,
    signal,
    m.web_core_usage_proxy_does_not_answer({}, { locale: getLocale() })
  );
}

/**
 * Sends one test request with an account that waits for quota. An answer means that the test passed
 * and that the proxy can use the account again; a refused test is an error.
 */
export async function recheckProviderProxyAccount(
  accountId: string,
  signal?: AbortSignal
): Promise<ProviderProxyStatus> {
  return settle(
    apiClient.POST("/api/provider-proxy/accounts/{account_id}/recheck", {
      params: { path: { account_id: accountId } },
      signal,
    }),
    isProxyStatus,
    signal,
    m.web_core_usage_test_failed({}, { locale: getLocale() })
  );
}

/**
 * Tests the address and the keys, then saves them. A refused test saves nothing. The body has the
 * keys, so a caller must not keep it after the request.
 */
export async function connectProviderProxy(
  body: ProviderProxyConnectRequest,
  signal?: AbortSignal
): Promise<ProviderProxyStatus> {
  return settle(
    apiClient.PUT("/api/provider-proxy", { body, signal }),
    isProxyStatus,
    signal,
    m.web_core_usage_proxy_save_failed({}, { locale: getLocale() })
  );
}

/** Changes the switches or the routes of a saved proxy. The address and the keys stay. */
export async function updateProviderProxy(
  body: ProviderProxyPatch,
  signal?: AbortSignal
): Promise<ProviderProxyStatus> {
  return settle(
    apiClient.PATCH("/api/provider-proxy", { body, signal }),
    isProxyStatus,
    signal,
    m.web_core_usage_proxy_save_failed({}, { locale: getLocale() })
  );
}

/** Deletes the address and both keys. */
export async function disconnectProviderProxy(signal?: AbortSignal): Promise<ProviderProxyStatus> {
  return settle(
    apiClient.DELETE("/api/provider-proxy", { signal }),
    isProxyStatus,
    signal,
    m.web_core_usage_proxy_save_failed({}, { locale: getLocale() })
  );
}

interface ClientResult {
  data?: unknown;
  error?: unknown;
  response: Response;
}

/** Maps a client call to its answer or a typed error; no answer at all is "unreachable". */
async function settle<Answer>(
  request: Promise<ClientResult>,
  isAnswer: (data: unknown) => data is Answer,
  signal: AbortSignal | undefined,
  fallback: string
): Promise<Answer> {
  let result: ClientResult;
  try {
    result = await request;
  } catch (error) {
    if (signal?.aborted) throw error;
    throw new ProviderUsageApiError(m.web_core_daemon_unavailable({}, { locale: getLocale() }), 0);
  }
  const { data, error, response } = result;
  if (!response.ok || error !== undefined) {
    throw new ProviderUsageApiError(
      defaultApiErrorMessage(fallback, response, error),
      response.status,
      errorCode(error)
    );
  }
  if (!isAnswer(data)) {
    throw new ProviderUsageApiError(
      m.web_core_fallback_unexpected_response({ fallback }, { locale: getLocale() }),
      response.status
    );
  }
  return data;
}

/**
 * Usage errors are flat (`{error, code}`); profile errors nest them
 * (`{error: {code, message}}`).
 */
function errorCode(payload: unknown): string | undefined {
  return apiErrorCode(nestedError(payload) ?? payload);
}

function nestedError(payload: unknown): object | undefined {
  if (payload == null || typeof payload !== "object") return undefined;
  const candidate = Reflect.get(payload, "error");
  return candidate != null && typeof candidate === "object" ? candidate : undefined;
}

function isEnvelope(payload: unknown): payload is ProviderUsageEnvelope {
  return (
    payload != null &&
    typeof payload === "object" &&
    Array.isArray(Reflect.get(payload, "targets")) &&
    typeof Reflect.get(payload, "revision") === "number"
  );
}

function isProxyStatus(payload: unknown): payload is ProviderProxyStatus {
  return (
    payload != null &&
    typeof payload === "object" &&
    typeof Reflect.get(payload, "state") === "string" &&
    typeof Reflect.get(payload, "has_management_key") === "boolean"
  );
}
