import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_routes";
import { queryOptions } from "@tanstack/react-query";
import { computerApiPath, daemonFetch, defaultApiErrorMessage } from "@/lib/api-client";
import type { OperationRequestBody, OperationResponse } from "@/lib/api-contract";
import { computerQueryKey, isRemoteComputerId } from "@/lib/computer-scope";
import { listVaultSecrets, VAULT_QUERY_INTERVALS } from "@/systems/vault";
import { browserKeys } from "@/systems/browser";
import { settingsKeys } from "@/systems/settings";

export interface BrowserScope {
  computerId: string;
  profile: string;
}

type EngineStatus = OperationResponse<"browserStatus", 200>;
type InstallResult =
  | OperationResponse<"browserInstall", 200>
  | OperationResponse<"browserInstall", 202>;
export type BrowserProfile = OperationResponse<"browserProfiles", 200>["profiles"][number];
export type GeneralSettings = OperationResponse<"getSettingsGeneral", 200>;
type UpdateGeneral = OperationRequestBody<"updateSettingsGeneral">;

export class BrowserSettingsError extends Error {
  constructor(
    message: string,
    readonly status: number,
    readonly code?: string
  ) {
    super(message);
    this.name = "BrowserSettingsError";
  }
}

async function request<T>(computer: string, path: string, init: RequestInit): Promise<T> {
  const response = await daemonFetch(computerApiPath(computer, path), {
    ...init,
    headers: init.body ? { "Content-Type": "application/json" } : undefined,
  });
  if (!response.ok) {
    const error: unknown = await response.json().catch(() => null);
    const code =
      error && typeof error === "object" && "code" in error && typeof error.code === "string"
        ? error.code
        : undefined;
    if (
      isRemoteComputerId(computer) &&
      (path.startsWith("/api/browser-profiles") ||
        path.startsWith("/api/browser-vault-policies")) &&
      (response.status === 501 || (!code && [404, 405].includes(response.status)))
    ) {
      throw new BrowserSettingsError(
        m.web_routes_update_remote_browser({}, { locale: getLocale() }),
        501,
        "browser_scope_unavailable"
      );
    }
    throw new BrowserSettingsError(
      error && typeof error === "object" && "message" in error && typeof error.message === "string"
        ? error.message
        : defaultApiErrorMessage(
            m.web_routes_could_not_complete_the_browser_operation({}, { locale: getLocale() }),
            response,
            error
          ),
      response.status,
      code
    );
  }
  return response.json();
}

export function browserConfigOptions(computerId: string) {
  return queryOptions({
    queryKey: settingsKeys.forComputer(computerId).section("general"),
    queryFn: ({ signal }) =>
      request<GeneralSettings>(computerId, "/api/settings/general", { signal }),
    retry: false,
  });
}

export function saveBrowserConfig(computerId: string, body: UpdateGeneral) {
  return request<OperationResponse<"updateSettingsGeneral", 200>>(
    computerId,
    "/api/settings/general",
    {
      method: "PATCH",
      body: JSON.stringify(body),
    }
  );
}

export function browserSettingsApi(scope: BrowserScope) {
  const { computerId, profile } = scope;
  const profiles = "/api/browser-profiles";
  const policies = "/api/browser-vault-policies";
  const profilePath = (id: string) => profiles + "/" + encodeURIComponent(id);
  function call<T>(path: string, init: RequestInit, params: Record<string, string> = {}) {
    return request<T>(computerId, path + "?" + new URLSearchParams({ profile, ...params }), init);
  }
  return {
    engine: queryOptions({
      queryKey: browserKeys.engine(scope),
      queryFn: ({ signal }) => call<EngineStatus>("/api/browser/engine", { signal }),
      retry: false,
    }),
    async install() {
      const data = await call<InstallResult>("/api/browser/engine/install", { method: "POST" });
      return "status" in data ? data.status : data;
    },
    profiles: queryOptions({
      queryKey: browserKeys.profiles(scope),
      queryFn: ({ signal }) =>
        call<OperationResponse<"browserProfiles", 200>>(profiles, { signal }),
      retry: false,
    }),
    createProfile(name: string) {
      const body: OperationRequestBody<"browserProfileCreate"> = { id: name, name };
      return call<OperationResponse<"browserProfileCreate", 200>>(profiles, {
        method: "POST",
        body: JSON.stringify(body),
      });
    },
    clearProfile(id: string) {
      return call<OperationResponse<"browserProfileClear", 200>>(profilePath(id) + "/clear", {
        method: "POST",
      });
    },
    deleteProfile(id: string) {
      return call<OperationResponse<"browserProfileDelete", 200>>(profilePath(id), {
        method: "DELETE",
      });
    },
    secrets: queryOptions({
      queryKey: computerQueryKey(computerId, "vault", "list", "browser", ""),
      queryFn: async ({ signal }) =>
        isRemoteComputerId(computerId)
          ? (
              await request<OperationResponse<"listVaultSecrets", 200>>(
                computerId,
                "/api/vault/secrets?namespace=browser",
                { signal }
              )
            ).secrets
          : listVaultSecrets({ namespace: "browser" }, signal),
      ...VAULT_QUERY_INTERVALS,
      retry: false,
    }),
    policies: queryOptions({
      queryKey: browserKeys.policies(scope),
      queryFn: ({ signal }) =>
        call<OperationResponse<"browserVaultPolicies", 200>>(policies, { signal }),
      retry: false,
    }),
    putPolicy(body: OperationRequestBody<"browserVaultPut">) {
      return call<OperationResponse<"browserVaultPut", 200>>(policies, {
        method: "PUT",
        body: JSON.stringify(body),
      });
    },
    deletePolicy(ref: string) {
      return call<OperationResponse<"browserVaultDelete", 200>>(
        policies,
        { method: "DELETE" },
        { ref }
      );
    },
  };
}

export type BrowserSettingsApi = ReturnType<typeof browserSettingsApi>;
