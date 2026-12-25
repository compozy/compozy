import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/account";
import type { components } from "@compozy/client";

import {
  apiClient,
  apiErrorCode,
  apiRequestFailed,
  defaultApiErrorMessage,
  requireResponseData,
} from "@/lib/api-client";
import { isHostedBrowserMode } from "@/lib/hosted-browser-auth";
import { createStreamEventSource } from "@/lib/ticketed-event-source";

import { AccountApiError } from "./account-api-error";

export { AccountApiError } from "./account-api-error";

export type AccountStatusPayload = components["schemas"]["AccountStatusResponse"];
export type AccountGracePayload = components["schemas"]["AccountGrace"];
export type AccountSignInNoticePayload = components["schemas"]["AccountSignInNotice"];
export type AccountEmailPatchRequest = components["schemas"]["AccountEmailPatchRequest"];
export type AccountDeleteRequest = components["schemas"]["AccountDeleteRequest"];
export type AccountDeleteResponse = components["schemas"]["AccountDeleteResponse"];
export type AccountTokenPayload = components["schemas"]["AccountToken"];
export type AccountTokenListResponse = components["schemas"]["AccountTokenList"];
export type AccountTokenCreateRequest = components["schemas"]["AccountTokenCreate"];
export type AccountTokenCreatedResponse = components["schemas"]["AccountTokenCreated"];
export type AccountLoginRequest = components["schemas"]["AccountLoginRequest"];
export type AccountLoginResponse = components["schemas"]["AccountLoginResponse"];
export type AccountLogoutRequest = components["schemas"]["AccountLogoutRequest"];
export type AccountLogoutResponse = components["schemas"]["AccountLogoutResponse"];
export type AccountDevicePayload = components["schemas"]["AccountDevice"];
export type AccountDevicesResponse = components["schemas"]["AccountDevicesResponse"];
export type AccountDevicePatch = components["schemas"]["AccountDevicePatch"];
export type AccountApprovalPayload = components["schemas"]["AccountApproval"];
export type AccountApprovalsResponse = components["schemas"]["AccountApprovalsResponse"];
export type AccountApprovalDecisionRequest =
  components["schemas"]["AccountApprovalDecisionRequest"];
export type ApprovalDeliveryPayload = components["schemas"]["ApprovalDelivery"];
export type AccountSignInProgressPayload = components["schemas"]["AccountSignInProgress"];
export type AccountStateEventPayload = components["schemas"]["AccountStatePayload"];
export type AccountSubscriptionPayload = components["schemas"]["AccountSubscription"];
export type AccountCheckoutRequest = components["schemas"]["AccountCheckoutRequest"];
export type AccountBillingResponse = components["schemas"]["AccountBillingResponse"];

export type AccountChangedEventData = Omit<components["schemas"]["Change"], "approval"> & {
  state?: string;
  approval?: Partial<components["schemas"]["ApprovalResult"]>;
};

function parseRetryAfterSeconds(response: Response): number | undefined {
  const raw = response.headers.get("Retry-After")?.trim();
  if (!raw) return undefined;
  const parsed = Number(raw);
  if (Number.isFinite(parsed) && parsed > 0) {
    return Math.ceil(parsed);
  }
  const timestamp = Date.parse(raw);
  if (!Number.isNaN(timestamp)) {
    const diff = Math.ceil((timestamp - Date.now()) / 1000);
    return diff > 0 ? diff : undefined;
  }
  return undefined;
}

function throwAccountError(fallback: string, response: Response, error: unknown): never {
  throw new AccountApiError(
    defaultApiErrorMessage(fallback, response, error),
    response.status,
    apiErrorCode(error),
    parseRetryAfterSeconds(response)
  );
}

export async function fetchAccountStatus(
  signal?: AbortSignal,
  options: { refresh?: boolean } = {}
): Promise<AccountStatusPayload> {
  const { data, error, response } = await apiClient.GET("/api/account", {
    params: options.refresh ? { query: { refresh: true } } : undefined,
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throwAccountError(
      m.account_failed_to_fetch_account_status({}, { locale: getLocale() }),
      response,
      error
    );
  }
  return requireResponseData(
    data,
    response,
    m.account_failed_to_fetch_account_status({}, { locale: getLocale() })
  );
}

export async function patchAccountEmail(
  body: AccountEmailPatchRequest,
  signal?: AbortSignal
): Promise<AccountStatusPayload> {
  const { data, error, response } = await apiClient.PATCH("/api/account", { body, signal });
  if (apiRequestFailed(response, error)) {
    throwAccountError(
      m.account_failed_to_update_email_preference({}, { locale: getLocale() }),
      response,
      error
    );
  }
  return requireResponseData(
    data,
    response,
    m.account_failed_to_update_email_preference({}, { locale: getLocale() })
  );
}

export async function deleteAccount(
  confirmEmail: string,
  signal?: AbortSignal
): Promise<AccountDeleteResponse> {
  const { data, error, response } = await apiClient.DELETE("/api/account", {
    body: { confirm_email: confirmEmail },
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throwAccountError(
      m.account_failed_to_delete_account({}, { locale: getLocale() }),
      response,
      error
    );
  }
  return requireResponseData(
    data,
    response,
    m.account_failed_to_delete_account({}, { locale: getLocale() })
  );
}

export async function dismissAccountSignInNotices(signal?: AbortSignal): Promise<void> {
  const { error, response } = await apiClient.POST("/api/account/sign-in-notices/dismiss", {
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throwAccountError(
      m.account_failed_to_dismiss_sign_in_notices({}, { locale: getLocale() }),
      response,
      error
    );
  }
}

export async function fetchAccountTokens(signal?: AbortSignal): Promise<AccountTokenListResponse> {
  const { data, error, response } = await apiClient.GET("/api/account/tokens", { signal });
  if (apiRequestFailed(response, error)) {
    throwAccountError(
      m.account_failed_to_fetch_account_tokens({}, { locale: getLocale() }),
      response,
      error
    );
  }
  return requireResponseData(
    data,
    response,
    m.account_failed_to_fetch_account_tokens({}, { locale: getLocale() })
  );
}

export async function createAccountToken(
  name: string,
  signal?: AbortSignal
): Promise<AccountTokenCreatedResponse> {
  const { data, error, response } = await apiClient.POST("/api/account/tokens", {
    body: { name },
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throwAccountError(
      m.account_failed_to_create_account_token({}, { locale: getLocale() }),
      response,
      error
    );
  }
  return requireResponseData(
    data,
    response,
    m.account_failed_to_create_account_token({}, { locale: getLocale() })
  );
}

export async function revokeAccountToken(id: string, signal?: AbortSignal): Promise<void> {
  const { error, response } = await apiClient.DELETE("/api/account/tokens/{id}", {
    params: { path: { id } },
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throwAccountError(
      m.account_failed_to_revoke_account_token_id({ id }, { locale: getLocale() }),
      response,
      error
    );
  }
}

export async function startAccountLogin(
  body: AccountLoginRequest,
  signal?: AbortSignal
): Promise<AccountLoginResponse> {
  const { data, error, response } = await apiClient.POST("/api/account/login", { body, signal });
  if (apiRequestFailed(response, error)) {
    throwAccountError(
      m.account_failed_to_start_sign_in({}, { locale: getLocale() }),
      response,
      error
    );
  }
  return requireResponseData(
    data,
    response,
    m.account_failed_to_start_sign_in({}, { locale: getLocale() })
  );
}

export async function cancelAccountLogin(attemptId?: string, signal?: AbortSignal): Promise<void> {
  const { error, response } = await apiClient.DELETE("/api/account/login", {
    params: attemptId ? { query: { attempt_id: attemptId } } : undefined,
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throwAccountError(
      m.account_failed_to_cancel_sign_in({}, { locale: getLocale() }),
      response,
      error
    );
  }
}

export async function logoutAccount(
  body: AccountLogoutRequest,
  signal?: AbortSignal
): Promise<AccountLogoutResponse> {
  const { data, error, response } = await apiClient.POST("/api/account/logout", { body, signal });
  if (apiRequestFailed(response, error)) {
    throwAccountError(m.account_failed_to_sign_out({}, { locale: getLocale() }), response, error);
  }
  return requireResponseData(
    data,
    response,
    m.account_failed_to_sign_out({}, { locale: getLocale() })
  );
}

export async function fetchAccountDevices(signal?: AbortSignal): Promise<AccountDevicesResponse> {
  const { data, error, response } = await apiClient.GET("/api/account/devices", { signal });
  if (apiRequestFailed(response, error)) {
    throwAccountError(
      m.account_failed_to_fetch_account_devices({}, { locale: getLocale() }),
      response,
      error
    );
  }
  return requireResponseData(
    data,
    response,
    m.account_failed_to_fetch_account_devices({}, { locale: getLocale() })
  );
}

export async function patchAccountDevice(
  id: string,
  body: AccountDevicePatch,
  signal?: AbortSignal
): Promise<AccountDevicePayload> {
  const { data, error, response } = await apiClient.PATCH("/api/account/devices/{id}", {
    params: { path: { id } },
    body,
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throwAccountError(
      m.account_failed_to_update_device_id({ id }, { locale: getLocale() }),
      response,
      error
    );
  }
  return requireResponseData(
    data,
    response,
    m.account_failed_to_update_device_id({ id }, { locale: getLocale() })
  );
}

export async function revokeAccountDevice(id: string, signal?: AbortSignal): Promise<void> {
  const { error, response } = await apiClient.DELETE("/api/account/devices/{id}", {
    params: { path: { id } },
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throwAccountError(
      m.account_failed_to_revoke_device_id({ id }, { locale: getLocale() }),
      response,
      error
    );
  }
}

export async function fetchAccountApprovals(
  signal?: AbortSignal
): Promise<AccountApprovalsResponse> {
  const { data, error, response } = await apiClient.GET("/api/account/approvals", { signal });
  if (apiRequestFailed(response, error)) {
    throwAccountError(
      m.account_failed_to_fetch_pending_approvals({}, { locale: getLocale() }),
      response,
      error
    );
  }
  return requireResponseData(
    data,
    response,
    m.account_failed_to_fetch_pending_approvals({}, { locale: getLocale() })
  );
}

export async function decideAccountApproval(
  id: string,
  approve: boolean,
  signal?: AbortSignal
): Promise<ApprovalDeliveryPayload> {
  const { data, error, response } = await apiClient.POST("/api/account/approvals/{id}/decision", {
    params: { path: { id } },
    body: { approve },
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throwAccountError(
      m.account_failed_to_send_approval_decision({}, { locale: getLocale() }),
      response,
      error
    );
  }
  return requireResponseData(
    data,
    response,
    m.account_failed_to_send_approval_decision({}, { locale: getLocale() })
  );
}

export async function startAccountCheckout(
  interval: "year" | "month",
  signal?: AbortSignal
): Promise<AccountBillingResponse> {
  const { data, error, response } = await apiClient.POST("/api/account/checkout", {
    body: { interval },
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throwAccountError(
      m.account_failed_to_start_checkout({}, { locale: getLocale() }),
      response,
      error
    );
  }
  return requireResponseData(
    data,
    response,
    m.account_failed_to_start_checkout({}, { locale: getLocale() })
  );
}

export async function openAccountBillingPortal(
  signal?: AbortSignal
): Promise<AccountBillingResponse> {
  const { data, error, response } = await apiClient.POST("/api/account/billing-portal", {
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throwAccountError(
      m.account_failed_to_open_billing_portal({}, { locale: getLocale() }),
      response,
      error
    );
  }
  return requireResponseData(
    data,
    response,
    m.account_failed_to_open_billing_portal({}, { locale: getLocale() })
  );
}

export interface AccountStreamHandlers {
  onAccountChanged: (data: AccountChangedEventData) => void;
  onReset?: () => void;
  onError?: () => void;
}

/**
 * Opens the local controller's `/api/account/stream` subscription. The shell keeps it for the life
 * of the page, so a local one uses a WebSocket and stays out of the browser's request pool.
 * Emits `account.changed` events (including `evict_remote: true` on sign-out/switch).
 */
export function openAccountStream(
  handlers: AccountStreamHandlers,
  options: { url?: string } = {}
): () => void {
  if (typeof EventSource === "undefined") {
    return () => undefined;
  }
  const url = options.url ?? "/api/account/stream";
  const source = isHostedBrowserMode()
    ? new EventSource(url)
    : createStreamEventSource(url, { transport: "websocket", resumeWithLastEventId: true });
  const onChanged = (event: Event) => {
    if (!(event instanceof MessageEvent)) return;
    try {
      const parsed = JSON.parse(event.data) as
        | AccountChangedEventData
        | { data?: AccountChangedEventData };
      const data =
        parsed && typeof parsed === "object" && "data" in parsed && parsed.data
          ? parsed.data
          : (parsed as AccountChangedEventData);
      handlers.onAccountChanged(data);
    } catch {
      handlers.onAccountChanged({});
    }
  };
  const onReset = () => {
    handlers.onReset?.();
  };
  const onError = () => {
    handlers.onError?.();
  };
  source.addEventListener("account.changed", onChanged);
  source.addEventListener("stream_reset", onReset);
  source.addEventListener("error", onError);
  return () => {
    source.removeEventListener("account.changed", onChanged);
    source.removeEventListener("stream_reset", onReset);
    source.removeEventListener("error", onError);
    source.close();
  };
}

export interface AccountSignInStreamHandlers {
  onOpen?: () => void;
  onProgress?: (data: AccountSignInProgressPayload) => void;
  onState?: (data: AccountStateEventPayload) => void;
  onError?: () => void;
}

/**
 * Opens `/api/account/sign-in/events` to track an interactive device-code sign-in attempt.
 */
export function openAccountSignInStream(
  handlers: AccountSignInStreamHandlers,
  options: { url?: string } = {}
): () => void {
  if (typeof EventSource === "undefined") {
    return () => undefined;
  }
  const source = new EventSource(options.url ?? "/api/account/sign-in/events");
  const onProgress = (event: MessageEvent<string>) => {
    try {
      const parsed = JSON.parse(event.data) as AccountSignInProgressPayload;
      handlers.onProgress?.(parsed);
    } catch {
      // Ignore malformed SSE frames.
    }
  };
  const onState = (event: MessageEvent<string>) => {
    try {
      const parsed = JSON.parse(event.data) as AccountStateEventPayload;
      handlers.onState?.(parsed);
    } catch {
      // Ignore malformed SSE frames.
    }
  };
  const onError = () => {
    handlers.onError?.();
  };
  const onOpen = () => handlers.onOpen?.();
  source.addEventListener("open", onOpen);
  source.addEventListener("sign_in.progress", onProgress);
  source.addEventListener("account.state", onState);
  source.addEventListener("error", onError);
  return () => {
    source.removeEventListener("open", onOpen);
    source.removeEventListener("sign_in.progress", onProgress);
    source.removeEventListener("account.state", onState);
    source.removeEventListener("error", onError);
    source.close();
  };
}
