import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/computers";

/** Localizes the reason that stops remote access or its hosted route. A new code shows the text of the daemon. */
export function remoteDiagnosisText(
  code: string | undefined,
  message: string | undefined,
  locale: Locale = getLocale()
): string | undefined {
  switch (code) {
    case "remote_port_in_use":
      return m.computers_remote_port_in_use({}, { locale });
    case "remote_address_unavailable":
      return m.computers_remote_address_unavailable({}, { locale });
    case "remote_keys_missing":
      return m.computers_remote_keys_missing({}, { locale });
    case "remote_key_store_unavailable":
      return m.computers_remote_key_store_unavailable({}, { locale });
    case "remote_start_failed":
      return m.computers_remote_start_failed({}, { locale });
    case "hosted_cloud_unavailable":
      return m.computers_hosted_cloud_unavailable({}, { locale });
    case "hosted_connector_download_failed":
      return m.computers_hosted_connector_download_failed({}, { locale });
    case "hosted_connector_start_failed":
      return m.computers_hosted_connector_start_failed({}, { locale });
    case "hosted_connector_stopped":
      return m.computers_hosted_connector_stopped({}, { locale });
    case "hosted_connector_timeout":
      return m.computers_hosted_connector_timeout({}, { locale });
    case "hosted_port_blocked":
      return m.computers_hosted_port_blocked({}, { locale });
    case "hosted_route_tls_failed":
      return m.computers_hosted_route_tls_failed({}, { locale });
    case "hosted_dns_failed":
      return m.computers_hosted_dns_failed({}, { locale });
    case "hosted_descriptor_missing":
      return m.computers_hosted_descriptor_missing({}, { locale });
    default:
      return message?.trim() || undefined;
  }
}
