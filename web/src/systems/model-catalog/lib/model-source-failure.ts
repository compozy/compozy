import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_core";
import { ModelCatalogApiError } from "../adapters/model-catalog-api";
import type { ProviderModelSourceStatus } from "../types";

export function modelSourceFailureMessage(
  source: ProviderModelSourceStatus,
  locale: Locale = getLocale()
): string | null {
  if (source.refresh_state !== "failed") return null;
  switch (source.failure_reason) {
    case "auth_required":
      return m.web_core_sign_in_to_update_the_model_list({}, { locale });
    case "timeout":
      return m.web_core_the_model_list_took_too_long_to_update({}, { locale });
    default:
      return m.web_core_could_not_update_the_model_list_try_refreshing({}, { locale });
  }
}

/** Hide a request error only when its current provider failure is already displayed. */
export function modelRefreshErrorMessage(
  error: unknown,
  displayedSources: readonly ProviderModelSourceStatus[],
  locale: Locale = getLocale()
): string | null {
  if (!error) return null;
  const displayedFailure =
    error instanceof ModelCatalogApiError &&
    error.sources.some(
      source =>
        source.refresh_state === "failed" &&
        displayedSources.some(
          displayed =>
            displayed.source_id === source.source_id &&
            displayed.provider_id === source.provider_id &&
            displayed.refresh_state === "failed" &&
            displayed.failure_reason === source.failure_reason
        )
    );
  return displayedFailure
    ? null
    : m.web_core_could_not_refresh_the_model_list_try_again({}, { locale });
}
