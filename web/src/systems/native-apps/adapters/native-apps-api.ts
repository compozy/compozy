import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/desktop_apps";
import {
  apiClient,
  apiErrorCode,
  apiRequestFailed,
  defaultApiErrorMessage,
  requireResponseData,
} from "@/lib/api-client";

import type { NativeAppAccess, NativeAppGrant, NativeAppHolder, NativeAppStatus } from "../types";

const USER_SCOPE = "@user";

export class NativeAppsApiError extends Error {
  constructor(
    message: string,
    readonly status: number,
    readonly code?: string
  ) {
    super(message);
    this.name = "NativeAppsApiError";
  }
}

/** The daemon answers only to a person on the computer where it runs. */
export function isNativeAppsForbidden(error: unknown): boolean {
  return error instanceof NativeAppsApiError && error.status === 403;
}

function failure(message: string, response: Response, error: unknown) {
  return new NativeAppsApiError(
    defaultApiErrorMessage(message, response, error),
    response.status,
    apiErrorCode(error)
  );
}

function holderQuery(profile: string, holder: NativeAppHolder) {
  return {
    profile,
    workspace_id: holder.workspaceId || USER_SCOPE,
    agent_name: holder.agentName,
  };
}

export async function fetchNativeAppStatus(
  profile: string,
  signal?: AbortSignal
): Promise<NativeAppStatus> {
  const message = m.desktop_apps_load_status_failed({}, { locale: getLocale() });
  const { data, error, response } = await apiClient.GET("/api/native-apps/status", {
    params: { query: { profile } },
    signal,
  });
  if (apiRequestFailed(response, error)) throw failure(message, response, error);
  const { status } = requireResponseData(data, response, message);
  if (!status) throw new NativeAppsApiError(message, response.status);
  return status;
}

/** Every permission of one profile, for each project and the User scope. */
export async function fetchNativeAppGrants(
  profile: string,
  signal?: AbortSignal
): Promise<NativeAppGrant[]> {
  const message = m.desktop_apps_load_grants_failed({}, { locale: getLocale() });
  const { data, error, response } = await apiClient.GET("/api/native-apps/grants", {
    params: { query: { profile } },
    signal,
  });
  if (apiRequestFailed(response, error)) throw failure(message, response, error);
  return requireResponseData(data, response, message).grants ?? [];
}

export async function allowNativeApp(
  profile: string,
  holder: NativeAppHolder,
  appId: string,
  access: NativeAppAccess
): Promise<void> {
  const { error, response } = await apiClient.PUT("/api/native-apps/grants", {
    params: { query: holderQuery(profile, holder) },
    body: { app_id: appId, access },
  });
  if (apiRequestFailed(response, error)) {
    throw failure(m.desktop_apps_save_failed({}, { locale: getLocale() }), response, error);
  }
}

export async function revokeNativeApp(
  profile: string,
  holder: NativeAppHolder,
  appId: string
): Promise<void> {
  const { error, response } = await apiClient.DELETE("/api/native-apps/grants", {
    params: { query: { ...holderQuery(profile, holder), app_id: appId } },
  });
  if (apiRequestFailed(response, error)) {
    throw failure(m.desktop_apps_save_failed({}, { locale: getLocale() }), response, error);
  }
}

/** Stops the input of every agent, in each profile. */
export async function stopNativeApps(): Promise<void> {
  const { error, response } = await apiClient.POST("/api/native-apps/stop", {});
  if (apiRequestFailed(response, error)) {
    throw failure(m.desktop_apps_stop_failed({}, { locale: getLocale() }), response, error);
  }
}
