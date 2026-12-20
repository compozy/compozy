import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/computers";
import { apiClient, apiRequestFailed, requireResponseData } from "@/lib/api-client";

export async function fetchMigrationNotices(signal?: AbortSignal) {
  const { data, error, response } = await apiClient.GET("/api/migration-notices", { signal });
  const message = m.computers_couldnt_load_upgrade_notices({}, { locale: getLocale() });
  if (apiRequestFailed(response, error)) throw new Error(message);
  return requireResponseData(data, response, message);
}

export async function dismissMigrationNotice(key: string) {
  const { error, response } = await apiClient.POST("/api/migration-notices/{key}/dismiss", {
    params: { path: { key } },
  });
  if (apiRequestFailed(response, error))
    throw new Error(m.computers_couldnt_dismiss_the_upgrade_notice({}, { locale: getLocale() }));
}
