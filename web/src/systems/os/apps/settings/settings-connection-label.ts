import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/shell_apps";
import type { ConnectionStatus } from "@compozy/ui";

export function settingsConnectionLabel(
  connection: ConnectionStatus,
  locale: Locale = getLocale()
): string {
  const CONNECTION_LABEL: Record<ConnectionStatus, string> = {
    connected: m.shell_apps_compozy_os_running({}, { locale }),
    connecting: m.shell_apps_compozy_os_connecting({}, { locale }),
    disconnected: m.shell_apps_compozy_os_unreachable({}, { locale }),
    error: m.shell_apps_compozy_os_unreachable({}, { locale }),
  };

  return CONNECTION_LABEL[connection];
}
