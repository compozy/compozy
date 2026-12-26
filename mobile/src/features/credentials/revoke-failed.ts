import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_credentials";
import { Alert } from "react-native";

/** The access can still be open, so the failure of a revoke never passes in silence. */
export function revokeFailed(computer: string): void {
  const options = { locale: getLocale() };
  Alert.alert(
    m.mobile_credentials_revoke_failed({}, options),
    m.mobile_credentials_revoke_failed_text({ computer }, options)
  );
}
