import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/computers";
import {
  apiClient,
  apiErrorCode,
  apiRequestFailed,
  defaultApiErrorMessage,
  requireResponseData,
} from "@/lib/api-client";

import type {
  RemoteDevicePatchRequest,
  RemoteDevicePayload,
  RemoteDevicesResponse,
  RemoteLinkRequest,
  RemoteLinkResponse,
  RemotePatchRequest,
  RemoteStatusPayload,
} from "../types";

export class RemoteHostApiError extends Error {
  constructor(
    message: string,
    public readonly status: number,
    public readonly code?: string
  ) {
    super(message);
    this.name = "RemoteHostApiError";
  }
}

function throwRemoteError(fallback: string, response: Response, error: unknown): never {
  throw new RemoteHostApiError(
    defaultApiErrorMessage(fallback, response, error),
    response.status,
    apiErrorCode(error)
  );
}

export async function fetchRemoteStatus(signal?: AbortSignal): Promise<RemoteStatusPayload> {
  const { data, error, response } = await apiClient.GET("/api/remote", { signal });
  if (apiRequestFailed(response, error)) {
    throwRemoteError(
      m.computers_failed_to_fetch_remote_access_status({}, { locale: getLocale() }),
      response,
      error
    );
  }
  return requireResponseData(
    data,
    response,
    m.computers_failed_to_fetch_remote_access_status({}, { locale: getLocale() })
  );
}

export async function patchRemoteStatus(
  body: RemotePatchRequest,
  signal?: AbortSignal
): Promise<RemoteStatusPayload> {
  const { data, error, response } = await apiClient.PATCH("/api/remote", { body, signal });
  if (apiRequestFailed(response, error)) {
    throwRemoteError(
      m.computers_failed_to_update_remote_access_settings({}, { locale: getLocale() }),
      response,
      error
    );
  }
  return requireResponseData(
    data,
    response,
    m.computers_failed_to_update_remote_access_settings({}, { locale: getLocale() })
  );
}

export async function linkRemoteHost(
  body: RemoteLinkRequest = {},
  signal?: AbortSignal
): Promise<RemoteLinkResponse> {
  const { data, error, response } = await apiClient.POST("/api/remote/link", { body, signal });
  if (apiRequestFailed(response, error)) {
    throwRemoteError(
      m.computers_failed_to_link_this_computer({}, { locale: getLocale() }),
      response,
      error
    );
  }
  return requireResponseData(
    data,
    response,
    m.computers_failed_to_link_this_computer({}, { locale: getLocale() })
  );
}

export async function unlinkRemoteHost(signal?: AbortSignal): Promise<void> {
  const { error, response } = await apiClient.DELETE("/api/remote/link", { signal });
  if (apiRequestFailed(response, error)) {
    throwRemoteError(
      m.computers_failed_to_unlink_this_computer({}, { locale: getLocale() }),
      response,
      error
    );
  }
}

export async function fetchRemoteDevices(signal?: AbortSignal): Promise<RemoteDevicesResponse> {
  const { data, error, response } = await apiClient.GET("/api/remote/devices", { signal });
  if (apiRequestFailed(response, error)) {
    throwRemoteError(
      m.computers_failed_to_fetch_devices_allowed_on_this_computer({}, { locale: getLocale() }),
      response,
      error
    );
  }
  return requireResponseData(
    data,
    response,
    m.computers_failed_to_fetch_devices_allowed_on_this_computer({}, { locale: getLocale() })
  );
}

export async function patchRemoteDevice(
  id: string,
  body: RemoteDevicePatchRequest,
  signal?: AbortSignal
): Promise<RemoteDevicePayload> {
  const { data, error, response } = await apiClient.PATCH("/api/remote/devices/{id}", {
    params: { path: { id } },
    body,
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throwRemoteError(
      m.computers_failed_to_update_device_id({ id }, { locale: getLocale() }),
      response,
      error
    );
  }
  return requireResponseData(
    data,
    response,
    m.computers_failed_to_update_device_id({ id }, { locale: getLocale() })
  );
}

export async function revokeRemoteDevice(id: string, signal?: AbortSignal): Promise<void> {
  const { error, response } = await apiClient.DELETE("/api/remote/devices/{id}", {
    params: { path: { id } },
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throwRemoteError(
      m.computers_failed_to_revoke_device_id({ id }, { locale: getLocale() }),
      response,
      error
    );
  }
}
