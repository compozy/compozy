import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/settings_providers";
import { apiClient, apiRequestFailed, requireResponseData } from "@/lib/api-client";

import type { ProviderAdapterAction, ProviderAdapterResponse } from "../types";
import { throwProvidersError } from "./providers-api";

const FAILURE = {
  check: m.settings_providers_adapter_check_failed,
  update: m.settings_providers_adapter_update_failed,
  rollback: m.settings_providers_adapter_rollback_failed,
} as const;

/** Runs one action on the managed adapter of a provider. An update answers before it finishes. */
export async function runProviderAdapterAction(
  providerId: string,
  action: ProviderAdapterAction
): Promise<ProviderAdapterResponse> {
  const init = { params: { path: { provider_id: providerId } } };
  const { data, error, response } = await (action === "check"
    ? apiClient.POST("/api/providers/{provider_id}/adapter/check", init)
    : action === "update"
      ? apiClient.POST("/api/providers/{provider_id}/adapter/update", init)
      : apiClient.POST("/api/providers/{provider_id}/adapter/rollback", init));
  const fallback = FAILURE[action]({}, { locale: getLocale() });
  if (apiRequestFailed(response, error)) throwProvidersError(response, error, fallback);
  return requireResponseData(data, response, fallback);
}
