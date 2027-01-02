import { queryOptions } from "@tanstack/react-query";

import {
  fetchNativeAppGrants,
  fetchNativeAppStatus,
  isNativeAppsForbidden,
} from "../adapters/native-apps-api";
import { nativeAppKeys } from "./query-keys";

/** A stream that stops must not leave an old activity on the screen. */
const ACTIVITY_POLL_MS = 5_000;
/** macOS sends no event when a person gives a permission in its settings. */
const PERMISSION_POLL_MS = 5_000;

const retry = (count: number, error: Error) => !isNativeAppsForbidden(error) && count < 2;

/** The session catalog stream starts each new read of the status. */
export function nativeAppStatusOptions(profile: string) {
  return queryOptions({
    queryKey: nativeAppKeys.status(profile),
    queryFn: ({ signal }) => fetchNativeAppStatus(profile, signal),
    enabled: profile !== "",
    staleTime: 2_000,
    retry,
    refetchInterval: query => (query.state.data?.active ? ACTIVITY_POLL_MS : false),
  });
}

/** The settings page also waits for a system permission. */
export function nativeAppSettingsStatusOptions(profile: string) {
  return queryOptions({
    ...nativeAppStatusOptions(profile),
    refetchInterval: query => {
      const status = query.state.data;
      if (status?.state === "permission_missing") return PERMISSION_POLL_MS;
      return status?.active ? ACTIVITY_POLL_MS : false;
    },
  });
}

export function nativeAppGrantsOptions(profile: string) {
  return queryOptions({
    queryKey: nativeAppKeys.grants(profile),
    queryFn: ({ signal }) => fetchNativeAppGrants(profile, signal),
    enabled: profile !== "",
    staleTime: 5_000,
    retry,
  });
}
