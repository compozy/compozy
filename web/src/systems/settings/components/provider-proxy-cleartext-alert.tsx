import * as m from "@compozy/i18n/messages/settings_providers";
import { useLocale } from "@compozy/i18n/react";
import { ShieldAlert } from "@compozy/ui/icons";

import { Alert, AlertDescription, AlertTitle, Icon } from "@compozy/ui";

/** Keys and sessions travel as readable text on the private network. Show it before they do. */
export function ProviderProxyCleartextAlert() {
  const locale = useLocale();
  return (
    <Alert data-testid="settings-provider-proxy-cleartext" variant="warning">
      <Icon as={ShieldAlert} />
      <AlertTitle>{m.settings_providers_proxy_not_encrypted({}, { locale })}</AlertTitle>
      <AlertDescription>
        {m.settings_providers_proxy_not_encrypted_detail({}, { locale })}
      </AlertDescription>
    </Alert>
  );
}
