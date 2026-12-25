import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_core";
import createClient, { type Client } from "openapi-fetch";

import type { paths as compozyPaths } from "@compozy/client";
import { reportAccountGateResponse } from "./account-gate-signal";
import { createClientId } from "./client-id";
import {
  isRemoteComputerId,
  LOCAL_COMPUTER_ID,
  normalizeComputerId,
  onAccountScopeEvicted,
} from "./computer-scope";
import {
  buildBrowserDPoP,
  isHostedBrowserMode,
  reportHostedBrowserResponse,
  shouldAttachBrowserDPoP,
} from "./hosted-browser-auth";

export { LOCAL_COMPUTER_ID, type ComputerId } from "./computer-scope";

export const apiBaseUrl =
  typeof window === "undefined" ? "http://localhost" : window.location.origin;

export function computerApiBaseUrl(computerId?: string | null): string {
  const normalized = normalizeComputerId(computerId);
  if (normalized === LOCAL_COMPUTER_ID) return apiBaseUrl;
  return `${apiBaseUrl}/c/${encodeURIComponent(normalized)}`;
}

export function computerApiPath(computerId: string | null | undefined, path: string): string {
  const normalizedPath = path.startsWith("/") ? path : `/${path}`;
  const normalized = normalizeComputerId(computerId);
  if (normalized === LOCAL_COMPUTER_ID) return normalizedPath;
  return `/c/${encodeURIComponent(normalized)}${normalizedPath}`;
}

export const clientID = `web-${createClientId()}`;

// Trace ids are correlation values, not secrets: without browser crypto (some embedded or
// insecure contexts) fall back to Math.random rather than failing the request.
function randomHex(bytes: number): string {
  const values = new Uint8Array(bytes);
  if (typeof globalThis.crypto?.getRandomValues === "function") {
    globalThis.crypto.getRandomValues(values);
  } else {
    for (let index = 0; index < bytes; index++) values[index] = Math.floor(Math.random() * 256);
  }
  return Array.from(values, value => value.toString(16).padStart(2, "0")).join("");
}

/**
 * A W3C `traceparent` with the sampled flag off (`-00`), so the daemon's sample ratio stays
 * authoritative for traces the web client starts.
 */
function formatTraceparent(): string {
  return `00-${randomHex(16)}-${randomHex(8)}-00`;
}

// Daemon-bound requests carry an unsampled traceparent; any other origin never receives one.
function applyTraceparent(url: string, headers: Headers): void {
  if (new URL(url, apiBaseUrl).origin !== apiBaseUrl) {
    headers.delete("traceparent");
  } else if (!headers.has("traceparent")) {
    headers.set("traceparent", formatTraceparent());
  }
}

async function fetchWithHostedDPoP(
  input: RequestInfo | URL,
  init?: RequestInit
): Promise<Response> {
  if (input instanceof Request && init === undefined) {
    applyTraceparent(input.url, input.headers);
    if (!input.headers.get("DPoP")?.trim()) {
      input.headers.set("DPoP", await buildBrowserDPoP(input.method || "GET", input.url));
    }
    const response = await globalThis.fetch(input);
    await reportHostedBrowserResponse(response);
    return response;
  }
  const url = input instanceof Request ? input.url : String(input);
  const method = init?.method ?? (input instanceof Request ? input.method : "GET");
  const headers = new Headers(
    init?.headers ?? (input instanceof Request ? input.headers : undefined)
  );
  applyTraceparent(url, headers);
  if (!headers.get("DPoP")?.trim()) {
    headers.set("DPoP", await buildBrowserDPoP(method, url));
  }
  const response = await globalThis.fetch(input, { ...init, headers });
  await reportHostedBrowserResponse(response);
  return response;
}

const fetchDaemonResponse: typeof globalThis.fetch = (input, init) => {
  const url = input instanceof Request ? input.url : String(input);
  if (shouldAttachBrowserDPoP(url)) {
    return fetchWithHostedDPoP(input, init);
  }
  if (input instanceof Request && init === undefined) {
    applyTraceparent(input.url, input.headers);
    return globalThis.fetch(input);
  }
  const headers = new Headers(
    init?.headers ?? (input instanceof Request ? input.headers : undefined)
  );
  applyTraceparent(url, headers);
  return globalThis.fetch(input, { ...init, headers });
};

type DaemonCatalog = typeof import("@compozy/i18n/messages/daemon_errors");
let daemon: DaemonCatalog | undefined;
let pendingCatalog: Promise<DaemonCatalog> | undefined;

/**
 * The web client's only `fetch` for daemon requests: `apiClient`, adapters that call the daemon
 * directly, prompt streaming, and raw `Request`s. It applies the traceparent rule, attaches a
 * per-request browser DPoP proof on hosted origins, keeps the caller's `(input, init)` shape,
 * and delegates through `globalThis.fetch` at call time so tests can stub it after module import
 * (openapi-fetch captures its fetch at client creation).
 */
export const daemonFetch: typeof globalThis.fetch = async (input, init) => {
  const response = await fetchDaemonResponse(input, init);
  if (response.ok || daemon || getLocale() === "en") return response;

  // The adapters read error messages synchronously as soon as fetch resolves.
  try {
    pendingCatalog ??= import("@compozy/i18n/messages/daemon_errors");
    daemon = await pendingCatalog;
  } catch {
    // Preserve the original response if the chunk is unavailable. Retry on the next error.
    pendingCatalog = undefined;
  }
  return response;
};

function attachClientMiddleware(client: Client<compozyPaths>): Client<compozyPaths> {
  client.use({
    onRequest({ request }) {
      request.headers.set("X-Compozy-Client-ID", clientID);
      return request;
    },
    async onResponse({ response }) {
      if (isHostedBrowserMode()) {
        await reportHostedBrowserResponse(response);
      } else {
        await reportAccountGateResponse(response);
      }
      return undefined;
    },
  });
  return client;
}

export const apiClient = attachClientMiddleware(
  createClient<compozyPaths>({
    baseUrl: apiBaseUrl,
    fetch: daemonFetch,
  })
);

const remoteApiClients = new Map<string, Client<compozyPaths>>();

/**
 * Returns a computer-scoped OpenAPI client (ADR-004).
 *
 * Local (`"local"` or omitted) returns the unprefixed singleton `apiClient`; any remote
 * computer ID routes through the local controller's `/c/{computer_id}` bridge on the same origin.
 */
export function apiClientFor(computerId?: string | null): Client<compozyPaths> {
  if (!isRemoteComputerId(computerId)) return apiClient;
  const normalized = normalizeComputerId(computerId);
  let client = remoteApiClients.get(normalized);
  if (!client) {
    client = attachClientMiddleware(
      createClient<compozyPaths>({
        baseUrl: computerApiBaseUrl(normalized),
        fetch: daemonFetch,
      })
    );
    remoteApiClients.set(normalized, client);
  }
  return client;
}

/** Clears cached remote API clients (for account switches and tests). */
export function clearRemoteApiClients(): void {
  remoteApiClients.clear();
}

onAccountScopeEvicted(clearRemoteApiClients);

function isDaemonMessage(catalog: DaemonCatalog, key: string): key is keyof DaemonCatalog {
  return Object.hasOwn(catalog, key);
}

// These validation codes each cover several distinct recovery instructions.
const detailVariants: Partial<Record<keyof DaemonCatalog, readonly string[]>> = {
  daemon_errors_invalid_input: [
    "after",
    "limit",
    "page",
    "read_size",
    "result_size",
    "host",
    "revision",
    "key",
    "scope",
    "badge",
  ],
  daemon_errors_invalid_request: [
    "checkpoint_limit",
    "rewind_preview",
    "file_limit",
    "rewind",
    "fences",
    "recovery",
  ],
  daemon_errors_invalid_loop_execution_query: [
    "range",
    "offset",
    "bytes",
    "reader",
    "group",
    "timestamp",
    "workspace",
    "ids",
    "kind",
    "status",
    "limit",
    "cursor",
    "filters",
  ],
  daemon_errors_source_unreachable: ["repository", "authentication", "ref", "host"],
};

function localizedDaemonMessage(
  payload: object,
  code: string | undefined,
  detail: string | undefined
) {
  const locale = getLocale();
  if (!daemon || !code || locale === "en") return undefined;
  const providerError = Reflect.get(payload, "provider_error");
  if (providerError != null && providerError !== "") return undefined;
  const key = "daemon_errors_" + code;
  if (!isDaemonMessage(daemon, key)) return undefined;
  const summary = daemon[key]({}, { locale });
  if (!detail || detail === code || detail === daemon[key]({}, { locale: "en" })) return summary;
  for (const suffix of detailVariants[key] ?? []) {
    const variant = key + "_detail_" + suffix;
    if (isDaemonMessage(daemon, variant) && detail === daemon[variant]({}, { locale: "en" })) {
      return daemon[variant]({}, { locale });
    }
  }
  // Marketplace errors wrap a sentinel with a source name or an upstream cause.
  if (
    (code === "marketplace_source_not_found" || code === "source_unreachable") &&
    detail.startsWith(code + ": ")
  ) {
    return `${summary} ${detail.slice(code.length + 2)}`;
  }
  return `${summary} ${detail}`;
}

export function apiErrorMessage(error: unknown): string | undefined {
  if (typeof error === "string") {
    const normalized = error.trim();
    return normalized === "" ? undefined : normalized;
  }

  if (error == null || typeof error !== "object") {
    return undefined;
  }

  // Profiles, session panels and skill sources use { error: { code, message, ... } }.
  const nested = Reflect.get(error, "error");
  if (nested !== null && typeof nested === "object") {
    const providerError = Reflect.get(nested, "provider_error");
    if (providerError != null && providerError !== "") return undefined;
    const code = apiErrorCode(nested);
    if (
      code === "profile_invalid" ||
      code === "workspace_scope_field_forbidden" ||
      code === "extension_unavailable" ||
      code === "invalid_input" ||
      code === "panel_failed"
    ) {
      return localizedDaemonMessage(error, code, apiErrorStringField(nested, "message"));
    }
    return undefined;
  }
  const detail = apiErrorStringField(error, "error");
  return localizedDaemonMessage(error, apiErrorCode(error), detail) ?? detail;
}

export function defaultApiErrorMessage(
  fallback: string,
  response: Response,
  error: unknown
): string {
  return apiErrorMessage(error) ?? `${fallback}: ${response.status}`;
}

export function apiRequestFailed(response: Response, error: unknown): boolean {
  return !response.ok || error !== undefined;
}

export function requireResponseData<T>(
  data: T | undefined,
  response: Response,
  fallback: string
): T {
  if (data === undefined) {
    throw new Error(
      m.web_core_fallback_empty_response_status(
        { fallback, status: response.status },
        { locale: getLocale() }
      )
    );
  }
  return data;
}

function apiErrorStringField(error: unknown, key: string): string | undefined {
  if (error == null || typeof error !== "object") {
    return undefined;
  }
  const candidate = Reflect.get(error, key);
  if (typeof candidate !== "string") {
    return undefined;
  }
  const normalized = candidate.trim();
  return normalized === "" ? undefined : normalized;
}

/** The daemon's deterministic error code (`ErrorPayload.code`), when the body carries one. */
export function apiErrorCode(error: unknown): string | undefined {
  return apiErrorStringField(error, "code");
}

/** The turn the daemon reports as active on a fence refusal (`ErrorPayload.current_turn_id`). */
export function apiErrorCurrentTurnId(error: unknown): string | undefined {
  return apiErrorStringField(error, "current_turn_id");
}

/**
 * The queue cap a `queue_full` refusal names (`diagnostic.evidence.queue_cap`),
 * so the composer can say "N of N" and drop the queue affordance while full.
 */
export function apiErrorQueueCap(error: unknown): number | undefined {
  if (error == null || typeof error !== "object") {
    return undefined;
  }
  const diagnostic = Reflect.get(error, "diagnostic");
  if (diagnostic == null || typeof diagnostic !== "object") {
    return undefined;
  }
  const evidence = Reflect.get(diagnostic, "evidence");
  if (evidence == null || typeof evidence !== "object") {
    return undefined;
  }
  const cap = Reflect.get(evidence, "queue_cap");
  return typeof cap === "number" && Number.isInteger(cap) && cap > 0 ? cap : undefined;
}

/**
 * The human message of the structured diagnostic an error body carries
 * (`diagnostic.title` and `diagnostic.message`), rendered as the daemon renders it.
 */
export function apiErrorDiagnosticMessage(error: unknown): string | undefined {
  if (error == null || typeof error !== "object") {
    return undefined;
  }
  const diagnostic = Reflect.get(error, "diagnostic");
  const title = apiErrorStringField(diagnostic, "title");
  const message = apiErrorStringField(diagnostic, "message");
  const detail =
    title && message && message !== title ? `${title}: ${message}` : (title ?? message);
  const code = apiErrorCode(diagnostic) ?? apiErrorCode(error);
  return localizedDaemonMessage(error, code, detail) ?? detail;
}
