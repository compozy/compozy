import { useMutation } from "@tanstack/react-query";
import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/desktop_apps";
import { toast } from "@compozy/ui";

import { openPermissionSettings } from "../lib/desktop-permissions";

export function usePermissionSettings() {
  // react-doctor-disable-next-line react-doctor/query-mutation-missing-invalidation -- This only opens the system settings; no cached server state changes.
  return useMutation({
    mutationFn: openPermissionSettings,
    onError: () => toast.error(m.desktop_apps_open_settings_failed({}, { locale: getLocale() })),
  });
}
