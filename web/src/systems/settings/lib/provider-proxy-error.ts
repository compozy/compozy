import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/settings_providers";
import { ProviderUsageApiError } from "@/systems/provider-usage";

import { normalizeProviderProxyAddress } from "./provider-proxy";

export type ProviderProxyField = "address" | "client_key" | "management_key";

export interface ProviderProxyFormError {
  /** The field that has the wrong value, or null when no field can correct it. */
  field: ProviderProxyField | null;
  message: string;
}

/** Puts a refusal on the field that corrects it. The daemon saves nothing in each case. */
export function providerProxyFormError(
  error: Error | null,
  address: string,
  locale: Locale = getLocale()
): ProviderProxyFormError | null {
  if (!error) return null;
  switch (error instanceof ProviderUsageApiError ? error.code : undefined) {
    case "provider_proxy_unreachable":
      return {
        field: "address",
        message: m.settings_providers_proxy_does_not_answer_at(
          { address: normalizeProviderProxyAddress(address) },
          { locale }
        ),
      };
    case "provider_proxy_address_not_allowed":
    case "provider_proxy_private_http_acknowledgement_required":
      return { field: "address", message: error.message };
    case "provider_proxy_client_key_refused":
      return { field: "client_key", message: error.message };
    case "provider_proxy_management_key_refused":
      return { field: "management_key", message: error.message };
    default:
      return { field: null, message: error.message };
  }
}
